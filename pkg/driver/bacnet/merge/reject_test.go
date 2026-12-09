package merge

import (
	"testing"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"github.com/smart-core-os/sc-bos/pkg/driver/bacnet/comm"
)

func TestRejectLog(t *testing.T) {
	core, logs := observer.New(zapcore.WarnLevel)
	l := newRejectLog(zap.New(core))
	now := time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)
	l.now = func() time.Time { return now }
	rejected := comm.RejectedError{Value: -1, Reason: "below min 0"}

	l.log("usage", rejected)
	if logs.Len() != 1 {
		t.Fatalf("first rejection: %d log entries, want 1", logs.Len())
	}

	now = now.Add(time.Minute)
	l.log("usage", rejected)
	l.log("usage", rejected)
	if logs.Len() != 1 {
		t.Fatalf("repeat within the interval: %d log entries, want 1", logs.Len())
	}

	l.log("production", rejected)
	if logs.Len() != 2 {
		t.Fatalf("another reading: %d log entries, want 2", logs.Len())
	}

	now = now.Add(rejectLogEvery)
	l.log("usage", rejected)
	if logs.Len() != 3 {
		t.Fatalf("after the interval: %d log entries, want 3", logs.Len())
	}
	fields := logs.All()[2].ContextMap()
	if fields["reading"] != "usage" || fields["unloggedSinceLast"] != int64(2) {
		t.Errorf("fields = %v, want reading usage with 2 unlogged since last", fields)
	}
}
