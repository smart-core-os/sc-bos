package merge

import (
	"encoding/json"
	"errors"
	"math"
	"testing"

	"github.com/google/go-cmp/cmp"
	"google.golang.org/protobuf/testing/protocmp"

	"github.com/smart-core-os/sc-bos/pkg/driver/bacnet/comm"
	"github.com/smart-core-os/sc-bos/pkg/proto/electricpb"
)

// readDemand builds the demand a poll of cfg would produce, if each object named in cfg read the value in values.
// An object missing from values fails the test, so every object the config names must be given.
func readDemand(t *testing.T, cfg string, values map[string]float32) *electricpb.ElectricDemand {
	t.Helper()
	c, err := readElectricConfig([]byte(cfg))
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	r := newDemandReader(c.Demand)
	if len(r.reads) != len(values) {
		t.Errorf("read %d values, want %d", len(r.reads), len(values))
	}
	for i, src := range r.reads {
		obj, err := json.Marshal(src.Object)
		if err != nil {
			t.Fatal(err)
		}
		var name string
		_ = json.Unmarshal(obj, &name)
		v, ok := values[name]
		if !ok {
			t.Fatalf("read of unexpected object %s", obj)
		}
		if err := r.writes[i](v); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	return r.build()
}

func src(object string) string {
	return `{"device":1,"object":"` + object + `"}`
}

func f32(v float32) *float32 { return &v }

func TestElectricDemand_threePhase(t *testing.T) {
	phase := func(n string) string {
		return `{"current":` + src("i"+n) + `,"voltage":` + src("v"+n) + `,"lineVoltage":` + src("vll"+n) +
			`,"powerFactor":` + src("pf"+n) + `,"realPower":` + src("w"+n) +
			`,"apparentPower":` + src("va"+n) + `,"reactivePower":` + src("var"+n) + `}`
	}
	cfg := `{"name":"meter","kind":"Electric","demand":{` +
		`"current":` + src("i") + `,"voltage":` + src("v") + `,"powerFactor":` + src("pf") +
		`,"neutralCurrent":` + src("in") + `,"frequency":` + src("hz") +
		`,"phases":[` + phase("1") + `,` + phase("2") + `,` + phase("3") + `]}}`
	values := map[string]float32{
		"i": 10, "v": 230, "pf": 0.9, "in": 1.5, "hz": 50.02,
	}
	for i, n := range []string{"1", "2", "3"} {
		base := float32(i + 1)
		values["i"+n] = 10 * base
		values["v"+n] = 230 + base
		values["vll"+n] = 400 + base
		values["pf"+n] = 0.9
		values["w"+n] = 1000 * base
		values["va"+n] = 1100 * base
		values["var"+n] = 100 * base
	}

	got := readDemand(t, cfg, values)
	want := &electricpb.ElectricDemand{
		Current:     10,
		Voltage:     f32(230),
		PowerFactor: f32(0.9),
		// no total power sources, so these are the sums of the phases
		RealPower:      f32(6000),
		ApparentPower:  f32(6600),
		ReactivePower:  f32(600),
		NeutralCurrent: f32(1.5),
		Frequency:      f32(50.02),
		Phases: []*electricpb.ElectricPhase{
			{Current: f32(10), Voltage: f32(231), LineVoltage: f32(401), PowerFactor: f32(0.9), RealPower: f32(1000), ApparentPower: f32(1100), ReactivePower: f32(100)},
			{Current: f32(20), Voltage: f32(232), LineVoltage: f32(402), PowerFactor: f32(0.9), RealPower: f32(2000), ApparentPower: f32(2200), ReactivePower: f32(200)},
			{Current: f32(30), Voltage: f32(233), LineVoltage: f32(403), PowerFactor: f32(0.9), RealPower: f32(3000), ApparentPower: f32(3300), ReactivePower: f32(300)},
		},
	}
	if diff := cmp.Diff(want, got, protocmp.Transform()); diff != "" {
		t.Errorf("demand (-want +got):\n%s", diff)
	}
}

func TestElectricDemand_totalPowerSourceWins(t *testing.T) {
	cfg := `{"name":"meter","kind":"Electric","demand":{"realPower":` + src("w") +
		`,"phases":[{"realPower":` + src("w1") + `},{"realPower":` + src("w2") + `}]}}`
	got := readDemand(t, cfg, map[string]float32{"w": 5000, "w1": 1000, "w2": 2000})
	want := &electricpb.ElectricDemand{
		RealPower: f32(5000),
		Phases: []*electricpb.ElectricPhase{
			{RealPower: f32(1000)},
			{RealPower: f32(2000)},
		},
	}
	if diff := cmp.Diff(want, got, protocmp.Transform()); diff != "" {
		t.Errorf("demand (-want +got):\n%s", diff)
	}
}

func TestElectricDemand_singlePhase(t *testing.T) {
	cfg := `{"name":"meter","kind":"Electric","demand":{"current":` + src("i") + `,"realPower":` + src("w") + `}}`
	got := readDemand(t, cfg, map[string]float32{"i": 4, "w": 900})
	want := &electricpb.ElectricDemand{Current: 4, RealPower: f32(900)}
	if diff := cmp.Diff(want, got, protocmp.Transform()); diff != "" {
		t.Errorf("demand (-want +got):\n%s", diff)
	}
}

func TestElectricDemand_phaseKeepsItsIndex(t *testing.T) {
	// L2 isn't configured, but L3 is: L2 stays as an empty phase so L3 is still phases[2].
	cfg := `{"name":"meter","kind":"Electric","demand":{"phases":[{"current":` + src("i1") + `},{},{"current":` + src("i3") + `}]}}`
	got := readDemand(t, cfg, map[string]float32{"i1": 1, "i3": 3})
	want := &electricpb.ElectricDemand{
		Phases: []*electricpb.ElectricPhase{
			{Current: f32(1)},
			{},
			{Current: f32(3)},
		},
	}
	if diff := cmp.Diff(want, got, protocmp.Transform()); diff != "" {
		t.Errorf("demand (-want +got):\n%s", diff)
	}
}

func TestElectricDemand_trailingPhasesDropped(t *testing.T) {
	cfg := `{"name":"meter","kind":"Electric","demand":{"phases":[{"voltage":` + src("v1") + `}]}}`
	got := readDemand(t, cfg, map[string]float32{"v1": 230})
	want := &electricpb.ElectricDemand{
		Phases: []*electricpb.ElectricPhase{{Voltage: f32(230)}},
	}
	if diff := cmp.Diff(want, got, protocmp.Transform()); diff != "" {
		t.Errorf("demand (-want +got):\n%s", diff)
	}
}

func TestElectricDemand_noConfig(t *testing.T) {
	got := readDemand(t, `{"name":"meter","kind":"Electric"}`, nil)
	if diff := cmp.Diff(&electricpb.ElectricDemand{}, got, protocmp.Transform()); diff != "" {
		t.Errorf("demand (-want +got):\n%s", diff)
	}
}

func TestElectricDemand_rejectsImplausibleReadings(t *testing.T) {
	const cfg = `{"name":"m","kind":"Electric","demand":{
		"current":{"device":1,"object":"AnalogInput:1","min":0,"max":100},
		"phases":[{"voltage":{"device":1,"object":"AnalogInput:2"}}]}}`
	c, err := readElectricConfig([]byte(cfg))
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name      string
		responses []any
		wantProp  string
	}{
		{"current above max", []any{float32(101), float32(230)}, "current"},
		{"current below min", []any{float32(-1), float32(230)}, "current"},
		{"phase voltage NaN", []any{float32(10), float32(math.NaN())}, "L1 voltage"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newDemandReader(c.Demand)
			var errs []error
			for i, v := range tt.responses {
				if err := r.writes[i](v); err != nil {
					errs = append(errs, err)
				}
			}
			if len(errs) != 1 || !errors.Is(errs[0], comm.ErrRejected) {
				t.Fatalf("errs = %v, want one rejection", errs)
			}
			var rp comm.ErrReadProperty
			if !errors.As(errs[0], &rp) || rp.Prop != tt.wantProp {
				t.Errorf("err = %v, want it named %q", errs[0], tt.wantProp)
			}
		})
	}
}
