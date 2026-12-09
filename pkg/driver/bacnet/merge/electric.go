package merge

import (
	"context"
	"encoding/json"
	"fmt"

	"go.uber.org/multierr"
	"go.uber.org/zap"
	"google.golang.org/protobuf/proto"

	"github.com/smart-core-os/sc-bos/pkg/driver/bacnet/comm"
	"github.com/smart-core-os/sc-bos/pkg/driver/bacnet/config"
	"github.com/smart-core-os/sc-bos/pkg/driver/bacnet/known"
	"github.com/smart-core-os/sc-bos/pkg/node"
	"github.com/smart-core-os/sc-bos/pkg/proto/electricpb"
	"github.com/smart-core-os/sc-bos/pkg/task"
	"github.com/smart-core-os/sc-bos/pkg/trait"
)

type electricConfig struct {
	config.Trait
	Demand *electricDemandConfig `json:"demand,omitempty"`
}

type electricDemandConfig struct {
	// Totals for the device. LineVoltage is ignored here; line-to-line voltages belong to Phases.
	*ElectricPhaseConfig
	// Per-phase values, L1 first. The phases' real, apparent and reactive powers are summed into the device
	// totals when the embedded config has no source for them.
	Phases [3]ElectricPhaseConfig `json:"phases,omitempty"`

	NeutralCurrent *config.ValueSource `json:"neutralCurrent,omitempty"`
	Frequency      *config.ValueSource `json:"frequency,omitempty"`
}

type ElectricPhaseConfig struct {
	Current *config.ValueSource `json:"current,omitempty"`
	Voltage *config.ValueSource `json:"voltage,omitempty"` // line-to-neutral
	// The voltage between this phase and the next: L1-L2 on Phases[0], L2-L3 on Phases[1], L3-L1 on Phases[2].
	// Only read for an entry of Phases.
	LineVoltage *config.ValueSource `json:"lineVoltage,omitempty"`
	// Only read for the device total; ElectricPhase has no rating.
	Rating *config.ValueSource `json:"rating,omitempty"`

	PowerFactor   *config.ValueSource `json:"powerFactor,omitempty"`
	RealPower     *config.ValueSource `json:"realPower,omitempty"`
	ApparentPower *config.ValueSource `json:"apparentPower,omitempty"`
	ReactivePower *config.ValueSource `json:"reactivePower,omitempty"`
}

func readElectricConfig(raw []byte) (cfg electricConfig, err error) {
	err = json.Unmarshal(raw, &cfg)
	return
}

type electricTrait struct {
	client *comm.Client
	known  known.Context
	fault  *traitFault
	logger *zap.Logger

	model *electricpb.Model
	*electricpb.ModelServer
	config   electricConfig
	pollTask *task.Intermittent
	rejects  *rejectLog
}

func newElectric(client *comm.Client, devices known.Context, fault *traitFault, config config.RawTrait, logger *zap.Logger) (*electricTrait, error) {
	cfg, err := readElectricConfig(config.Raw)
	if err != nil {
		return nil, err
	}
	model := electricpb.NewModel()
	_, _ = model.UpdateDemand(&electricpb.ElectricDemand{}) // reset defaults
	t := &electricTrait{
		client:      client,
		known:       devices,
		fault:       fault,
		logger:      logger,
		model:       model,
		ModelServer: electricpb.NewModelServer(model),
		config:      cfg,
		rejects:     newRejectLog(logger),
	}
	t.pollTask = task.NewIntermittent(t.startPoll)
	return t, nil
}

func (t *electricTrait) AnnounceSelf(a node.Announcer) node.Undo {
	return a.Announce(t.config.Name,
		node.HasServer(electricpb.RegisterElectricApiServer, electricpb.ElectricApiServer(t)),
		node.HasTrait(trait.Electric),
	)
}

func (t *electricTrait) GetDemand(ctx context.Context, request *electricpb.GetDemandRequest) (*electricpb.ElectricDemand, error) {
	_, err := t.pollPeer(ctx)
	if err != nil {
		return nil, err
	}
	return t.ModelServer.GetDemand(ctx, request)
}

func (t *electricTrait) PullDemand(request *electricpb.PullDemandRequest, server electricpb.ElectricApi_PullDemandServer) error {
	err := t.pollTask.Attach(server.Context())
	if err != nil {
		return err
	}

	// avoid returning the zero value if we are the first to attach since reboot
	timeoutCtx, cleanup := context.WithTimeout(server.Context(), t.config.PollTimeoutDuration())
	defer cleanup()
	for change := range t.model.PullDemand(timeoutCtx) {
		if !proto.Equal(change.Value, &electricpb.ElectricDemand{}) { // skip zero value
			break
		}
	}

	return t.ModelServer.PullDemand(request, server)
}

func (t *electricTrait) startPoll(init context.Context) (stop task.StopFn, err error) {
	return startPoll(init, "electric", t.config.PollPeriodDuration(), t.config.PollTimeoutDuration(), t.logger, func(ctx context.Context) error {
		_, err := t.pollPeer(ctx)
		return err
	})
}

func (t *electricTrait) pollPeer(ctx context.Context) (*electricpb.ElectricDemand, error) {
	r := newDemandReader(t.config.Demand)

	var errs []error
	for i, response := range comm.ReadPropertiesChunked(ctx, t.client, t.known, t.config.ChunkSize, r.reads...) {
		if err := r.writes[i](response); err != nil {
			errs = append(errs, err)
		}
	}
	logRejected(t.rejects, errs)
	t.fault.update(t.config.Name, trait.Electric, errs)
	if len(errs) > 0 {
		return nil, multierr.Combine(errs...)
	}

	return t.model.UpdateDemand(r.build())
}

func (t *electricTrait) PollTask() *task.Intermittent { return t.pollTask }

// demandReader plans one poll: which values to read, and where each one goes in the demand.
// reads and writes are parallel slices.
type demandReader struct {
	reads  []config.ValueSource
	writes []func(v any) error // v is already scaled

	total  *electricpb.ElectricDemand
	phases []*electricpb.ElectricPhase
}

func newDemandReader(cfg *electricDemandConfig) *demandReader {
	r := &demandReader{total: &electricpb.ElectricDemand{}}
	if cfg == nil {
		return r
	}

	if c := cfg.ElectricPhaseConfig; c != nil {
		d := r.total
		r.read("current", c.Current, func(v float32) { d.Current = v })
		r.read("voltage", c.Voltage, func(v float32) { d.Voltage = &v })
		r.read("rating", c.Rating, func(v float32) { d.Rating = v })
		r.read("powerFactor", c.PowerFactor, func(v float32) { d.PowerFactor = &v })
		r.read("realPower", c.RealPower, func(v float32) { d.RealPower = &v })
		r.read("apparentPower", c.ApparentPower, func(v float32) { d.ApparentPower = &v })
		r.read("reactivePower", c.ReactivePower, func(v float32) { d.ReactivePower = &v })
	}
	r.read("neutralCurrent", cfg.NeutralCurrent, func(v float32) { r.total.NeutralCurrent = &v })
	r.read("frequency", cfg.Frequency, func(v float32) { r.total.Frequency = &v })

	// Keep phases up to the last configured one, so each phase stays at its own index.
	n := 0
	for i, c := range cfg.Phases {
		if c != (ElectricPhaseConfig{}) {
			n = i + 1
		}
	}
	for i, c := range cfg.Phases[:n] {
		phase := fmt.Sprintf("L%d ", i+1)
		p := &electricpb.ElectricPhase{}
		r.phases = append(r.phases, p)
		r.read(phase+"current", c.Current, func(v float32) { p.Current = &v })
		r.read(phase+"voltage", c.Voltage, func(v float32) { p.Voltage = &v })
		r.read(phase+"lineVoltage", c.LineVoltage, func(v float32) { p.LineVoltage = &v })
		r.read(phase+"powerFactor", c.PowerFactor, func(v float32) { p.PowerFactor = &v })
		r.read(phase+"realPower", c.RealPower, func(v float32) { p.RealPower = &v })
		r.read(phase+"apparentPower", c.ApparentPower, func(v float32) { p.ApparentPower = &v })
		r.read(phase+"reactivePower", c.ReactivePower, func(v float32) { p.ReactivePower = &v })
	}
	return r
}

// read plans a read of src, named prop in errors, whose value is passed to set.
// A value that isn't a plausible reading is reported as an error matching comm.ErrRejected.
func (r *demandReader) read(prop string, src *config.ValueSource, set func(float32)) {
	if src == nil {
		return
	}
	r.reads = append(r.reads, *src)
	r.writes = append(r.writes, func(v any) error {
		f, err := comm.CheckedFloat32Value(*src, v)
		if err != nil {
			return comm.ErrReadProperty{Prop: prop, Cause: err}
		}
		set(f)
		return nil
	})
}

// build returns the demand once every write has been applied.
func (r *demandReader) build() *electricpb.ElectricDemand {
	dst := r.total
	dst.Phases = r.phases

	// Without a source for a total power, the total is the sum of the phases.
	// Power factor isn't summed: it doesn't add up across phases.
	var power, apparent, reactive float32
	for _, p := range r.phases {
		power += p.GetRealPower()
		apparent += p.GetApparentPower()
		reactive += p.GetReactivePower()
	}
	if dst.RealPower == nil && power != 0 {
		dst.RealPower = &power
	}
	if dst.ApparentPower == nil && apparent != 0 {
		dst.ApparentPower = &apparent
	}
	if dst.ReactivePower == nil && reactive != 0 {
		dst.ReactivePower = &reactive
	}
	return dst
}
