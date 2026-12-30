package auto

import (
	"math"
	"testing"

	"github.com/smart-core-os/sc-bos/pkg/proto/electricpb"
)

func TestElectricThreePhase(t *testing.T) {
	d := &electricpb.ElectricDemand{
		Current:       30,
		Voltage:       new(float32(240)),
		PowerFactor:   new(float32(0.9)),
		RealPower:     new(float32(6480)),
		ApparentPower: new(float32(7200)),
		ReactivePower: new(float32(720)),
	}
	ElectricThreePhase(d)

	if len(d.Phases) != 3 {
		t.Fatalf("got %d phases, want 3", len(d.Phases))
	}
	near := func(what string, got, want, tol float32) {
		t.Helper()
		if math.Abs(float64(got-want)) > float64(tol) {
			t.Errorf("%s = %v, want %v ± %v", what, got, want, tol)
		}
	}
	var current, power, apparent, reactive float32
	for _, p := range d.Phases {
		current += p.GetCurrent()
		power += p.GetRealPower()
		apparent += p.GetApparentPower()
		reactive += p.GetReactivePower()
		near("phase voltage", p.GetVoltage(), 240, 1.5)
		near("line voltage", p.GetLineVoltage(), 240*sqrt3, 3)
	}
	near("average line current", current/3, d.Current, 0.01)
	near("summed real power", power, *d.RealPower, 0.5)
	near("summed apparent power", apparent, *d.ApparentPower, 0.5)
	near("summed reactive power", reactive, *d.ReactivePower, 0.5)
	if d.NeutralCurrent == nil || *d.NeutralCurrent < 0 || *d.NeutralCurrent > d.Current {
		t.Errorf("neutral current = %v, want 0-%v", d.NeutralCurrent, d.Current)
	}
	near("frequency", d.GetFrequency(), 50, 0.05)
}
