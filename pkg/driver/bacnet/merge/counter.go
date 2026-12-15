package merge

import (
	"fmt"
	"sync"
	"time"

	"github.com/smart-core-os/sc-bos/pkg/driver/bacnet/comm"
)

// defaultCounterResetAfter is how long a meter counter must read below its last stored value before the lower
// value is taken as a meter reset or rollover, when the meter config doesn't set counterResetAfter.
const defaultCounterResetAfter = 15 * time.Minute

// counterGuard rejects readings of a counter that only ever goes up, like a meter's energy total, that are lower
// than the last stored reading.
//
// A meter that is reset, replaced, or whose register rolls over also reads lower, and keeps reading lower.
// A gateway glitch, like a single zero, doesn't last. So a lower reading is taken as the counter's new base once
// the readings have stayed below the last stored value, without falling further, for resetAfter.
// Until then each lower reading is rejected and history records nothing for it.
//
// The last stored value is held in memory, so after a restart the first reading is accepted whatever it is.
type counterGuard struct {
	resetAfter time.Duration

	mu       sync.Mutex
	last     float32
	hasLast  bool
	lowSince time.Time // when readings fell below last, zero while they haven't
	lowLast  float32   // the latest reading below last, valid while lowSince is set
}

// check returns nil if v, read at now, can be stored, or an error matching comm.ErrRejected if it can't.
// Call accept once v has been stored.
func (g *counterGuard) check(v float32, now time.Time) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.hasLast || v >= g.last {
		g.lowSince = time.Time{}
		return nil
	}
	if g.lowSince.IsZero() || v < g.lowLast {
		g.lowSince = now
	}
	g.lowLast = v
	if now.Sub(g.lowSince) >= g.resetAfter {
		return nil
	}
	return comm.RejectedError{
		Value: float64(v),
		Reason: fmt.Sprintf("counter went backwards from %v; it is taken as a reset if it stays lower for %v",
			g.last, g.resetAfter),
	}
}

// accept records v as the counter's last stored value.
func (g *counterGuard) accept(v float32) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.last = v
	g.hasLast = true
	g.lowSince = time.Time{}
}
