package historypb

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/testing/protocmp"

	"github.com/smart-core-os/sc-bos/pkg/history/memstore"
	"github.com/smart-core-os/sc-bos/pkg/proto/electricpb"
	"github.com/smart-core-os/sc-bos/pkg/proto/timepb"
)

// History stores the whole ElectricDemand, so per-phase values, neutral current and frequency come back as recorded.
func TestElectricServer_perPhaseRoundTrip(t *testing.T) {
	f := func(v float32) *float32 { return &v }
	want := &electricpb.ElectricDemand{
		Current:        10,
		RealPower:      f(6000),
		NeutralCurrent: f(1.5),
		Frequency:      f(49.98),
		Phases: []*electricpb.ElectricPhase{
			{Current: f(10), Voltage: f(231), LineVoltage: f(401), RealPower: f(1000), PowerFactor: f(0.9)},
			{}, // a phase the meter doesn't report keeps its place
			{Current: f(30), Voltage: f(233), LineVoltage: f(403), RealPower: f(3000), ApparentPower: f(3300), ReactivePower: f(300)},
		},
	}
	payload, err := proto.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	store := memstore.New()
	if _, err := store.Append(t.Context(), payload); err != nil {
		t.Fatal(err)
	}

	res, err := NewElectricServer(store).ListElectricDemandHistory(t.Context(), &electricpb.ListElectricDemandHistoryRequest{
		Name:   "meter",
		Period: &timepb.Period{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.ElectricDemandRecords) != 1 {
		t.Fatalf("got %d records, want 1", len(res.ElectricDemandRecords))
	}
	if diff := cmp.Diff(want, res.ElectricDemandRecords[0].ElectricDemand, protocmp.Transform()); diff != "" {
		t.Errorf("demand (-want +got):\n%s", diff)
	}
}
