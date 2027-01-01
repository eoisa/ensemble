package sandbox

import (
	"context"
	"runtime"
	"time"

	"github.com/eoisa/ensemble/internal/observed"
	"github.com/tetratelabs/wazero"
)

// The host, never the guest, supplies time. Accept only the entire ordered
// sequence of completed checks from the specifically trusted WASI harness.
type progressKey struct{}
type suite struct {
	share   bool
	count   uint32
	invalid bool
	events  observed.Capture
}

func (s *suite) mark(n uint32, at time.Time) {
	if s.invalid || n == 0 || n != s.count+1 || n > 100000 {
		s.invalid = true
		return
	}
	s.count = n
	s.events.Output(at)
	// Give another runnable suite a turn only after a real comparison.
	// Yielding carries no credit and never extends the progress clock.
	if s.share && n%8 == 0 {
		runtime.Gosched()
	}
}
func (s *suite) finish(expected int) observed.Capture {
	if s.invalid || int(s.count) != expected || s.count < 2 {
		return observed.Capture{}
	}
	return s.events
}

// No guest memory, source data, clocks, files or other host capabilities
// cross this boundary. The import receives a single ordinal and returns void.
func registerProgress(ctx context.Context, r wazero.Runtime) error {
	_, err := r.NewHostModuleBuilder("ensemble_checker").NewFunctionBuilder().WithFunc(func(call context.Context, ordinal uint32) {
		if s, ok := call.Value(progressKey{}).(*suite); ok {
			s.mark(ordinal, time.Now())
		}
	}).Export("completed").Instantiate(ctx)
	return err
}
