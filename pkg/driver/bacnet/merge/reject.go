package merge

import (
	"errors"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/smart-core-os/sc-bos/pkg/driver/bacnet/comm"
)

// rejectLogEvery is how often each reading may log that it was rejected.
// A bad register is usually bad on every poll, so logging each one would bury everything else.
const rejectLogEvery = 10 * time.Minute

// rejectLog logs readings dropped as implausible, at most once per rejectLogEvery for each reading.
type rejectLog struct {
	logger *zap.Logger
	now    func() time.Time

	mu       sync.Mutex
	readings map[string]*rejectLogState
}

type rejectLogState struct {
	loggedAt time.Time
	unlogged int // rejections since loggedAt that weren't logged
}

func newRejectLog(logger *zap.Logger) *rejectLog {
	return &rejectLog{logger: logger, now: time.Now, readings: make(map[string]*rejectLogState)}
}

// log records that reading was dropped because of err.
func (l *rejectLog) log(reading string, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	s, ok := l.readings[reading]
	if !ok {
		s = &rejectLogState{}
		l.readings[reading] = s
	}
	if ok && now.Sub(s.loggedAt) < rejectLogEvery {
		s.unlogged++
		return
	}
	l.logger.Warn("dropped implausible reading, it will not be recorded",
		zap.String("reading", reading), zap.Error(err), zap.Int("unloggedSinceLast", s.unlogged))
	s.loggedAt = now
	s.unlogged = 0
}

// logRejected logs each error in errs that is a rejected reading.
func logRejected(l *rejectLog, errs []error) {
	for _, err := range errs {
		if !errors.Is(err, comm.ErrRejected) {
			continue
		}
		reading := "unknown"
		var rp comm.ErrReadProperty
		if errors.As(err, &rp) {
			reading = rp.Prop
		}
		l.log(reading, err)
	}
}
