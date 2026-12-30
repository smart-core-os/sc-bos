package auto

import (
	"math"
	"math/cmplx"

	"github.com/smart-core-os/sc-bos/pkg/proto/electricpb"
)

const sqrt3 = 1.7320508

// ElectricThreePhase fills in plausible three-phase values for a demand whose totals are already set:
// per-phase values that add up to the totals (with current as the average line current), line-to-line voltages,
// the neutral current that the phase imbalance implies, and the supply frequency.
func ElectricThreePhase(d *electricpb.ElectricDemand) {
	// split the load unevenly, the way real phases are
	var w [3]float32
	var sum float32
	for i := range w {
		w[i] = float32Between(0.28, 0.38)
		sum += w[i]
	}
	var lineCurrents [3]complex128
	d.Phases = make([]*electricpb.ElectricPhase, 3)
	for i := range d.Phases {
		share := w[i] / sum
		p := &electricpb.ElectricPhase{
			Current: new(3 * d.Current * share),
		}
		if d.Voltage != nil {
			p.Voltage = new(*d.Voltage + float32Between(-1.5, 1.5))
		}
		if d.PowerFactor != nil {
			p.PowerFactor = new(*d.PowerFactor + float32Between(-0.02, 0.02))
		}
		if d.RealPower != nil {
			p.RealPower = new(*d.RealPower * share)
		}
		if d.ApparentPower != nil {
			p.ApparentPower = new(*d.ApparentPower * share)
		}
		if d.ReactivePower != nil {
			p.ReactivePower = new(*d.ReactivePower * share)
		}
		d.Phases[i] = p
		lineCurrents[i] = cmplx.Rect(float64(*p.Current), -2*math.Pi*float64(i)/3)
	}
	for i, p := range d.Phases {
		next := d.Phases[(i+1)%3]
		if p.Voltage != nil && next.Voltage != nil {
			p.LineVoltage = new(sqrt3 * (*p.Voltage + *next.Voltage) / 2)
		}
	}
	d.NeutralCurrent = new(float32(cmplx.Abs(lineCurrents[0] + lineCurrents[1] + lineCurrents[2])))
	d.Frequency = new(float32Between(49.95, 50.05))
}
