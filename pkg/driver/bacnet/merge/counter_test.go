package merge

import (
	"errors"
	"testing"
	"time"

	"github.com/smart-core-os/sc-bos/pkg/driver/bacnet/comm"
)

func TestCounterGuard(t *testing.T) {
	const resetAfter = 15 * time.Minute
	t0 := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	at := func(d time.Duration) time.Time { return t0.Add(d) }

	// read checks v at time now and, if it passes, accepts it as a poll that stored it would
	read := func(g *counterGuard, v float32, now time.Time) error {
		err := g.check(v, now)
		if err == nil {
			g.accept(v)
		}
		return err
	}
	wantOK := func(t *testing.T, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("err = %v, want accepted", err)
		}
	}
	wantRejected := func(t *testing.T, err error) {
		t.Helper()
		if !errors.Is(err, comm.ErrRejected) {
			t.Fatalf("err = %v, want ErrRejected", err)
		}
	}

	t.Run("first reading, increases and repeats are accepted", func(t *testing.T) {
		g := &counterGuard{resetAfter: resetAfter}
		wantOK(t, read(g, 1000, at(0)))
		wantOK(t, read(g, 1000, at(time.Minute)))
		wantOK(t, read(g, 1000.5, at(2*time.Minute)))
	})

	t.Run("a transient drop is rejected and the counter carries on", func(t *testing.T) {
		g := &counterGuard{resetAfter: resetAfter}
		wantOK(t, read(g, 1000, at(0)))
		wantRejected(t, read(g, 0, at(time.Minute)))
		wantOK(t, read(g, 1001, at(2*time.Minute)))
		// the earlier drop doesn't count towards a later one
		wantRejected(t, read(g, 5, at(14*time.Minute)))
		wantRejected(t, read(g, 5, at(15*time.Minute)))
	})

	t.Run("a counter that stays lower for resetAfter is a reset", func(t *testing.T) {
		g := &counterGuard{resetAfter: resetAfter}
		wantOK(t, read(g, 1000, at(0)))
		wantRejected(t, read(g, 2, at(time.Minute)))
		wantRejected(t, read(g, 3, at(10*time.Minute)))
		wantOK(t, read(g, 4, at(16*time.Minute)))
		// counting from the new base
		wantOK(t, read(g, 5, at(17*time.Minute)))
		wantRejected(t, read(g, 1, at(18*time.Minute)))
	})

	t.Run("readings that keep falling are not a reset", func(t *testing.T) {
		g := &counterGuard{resetAfter: resetAfter}
		wantOK(t, read(g, 1000, at(0)))
		wantRejected(t, read(g, 500, at(time.Minute)))
		wantRejected(t, read(g, 400, at(10*time.Minute))) // falls again: the wait starts over
		wantRejected(t, read(g, 400, at(16*time.Minute)))
		wantOK(t, read(g, 400, at(25*time.Minute)))
	})

	t.Run("a reset that isn't stored is checked again", func(t *testing.T) {
		g := &counterGuard{resetAfter: resetAfter}
		wantOK(t, read(g, 1000, at(0)))
		wantRejected(t, read(g, 2, at(time.Minute)))
		if err := g.check(3, at(16*time.Minute)); err != nil {
			t.Fatalf("err = %v, want the reset accepted", err)
		}
		// the poll failed for another reason, so accept wasn't called
		wantOK(t, read(g, 3, at(17*time.Minute)))
	})
}
