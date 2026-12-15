package comm

import (
	"errors"
	"strings"
	"testing"

	"go.uber.org/multierr"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

func TestLogPollError_rejectedReadings(t *testing.T) {
	rejected := ErrReadProperty{Prop: "usage", Cause: RejectedError{Value: -1, Reason: "below min 0"}}

	t.Run("only rejections logs nothing", func(t *testing.T) {
		core, logs := observer.New(zapcore.WarnLevel)
		LogPollError(zap.New(core), "meter poll error", rejected)
		if logs.Len() != 0 {
			t.Errorf("logged %v, want nothing: rejections have their own rate-limited log", logs.All())
		}
	})

	t.Run("other errors are still logged without the rejections", func(t *testing.T) {
		core, logs := observer.New(zapcore.WarnLevel)
		other := ErrReadProperty{Prop: "production", Cause: errors.New("no response")}
		LogPollError(zap.New(core), "meter poll error", multierr.Combine(rejected, other))
		if logs.Len() != 1 {
			t.Fatalf("logged %d entries, want 1", logs.Len())
		}
		msg := logs.All()[0].ContextMap()["err"].(string)
		if !strings.Contains(msg, "no response") || strings.Contains(msg, "rejected") {
			t.Errorf("err = %q, want the read failure only", msg)
		}
	})
}
