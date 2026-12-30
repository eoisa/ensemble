package execution

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/eoisa/isa-harness/internal/core"
)

type processSample struct {
	at       time.Time
	assigned map[core.Scope]int
}

func (e *Engine) reportWorkers(ctx context.Context, slots int, sample processSample) {
	// Lock contention in one customer must not stall check-ins in the next.
	// Bound the timing error even if the sample was waiting for a connection.
	batch, done := context.WithDeadline(ctx, sample.at.Add(3*time.Second))
	defer done()
	scopes := make(chan core.Scope, len(sample.assigned))
	for scope := range sample.assigned {
		scopes <- scope
	}
	close(scopes)
	var missed atomic.Int64
	var wg sync.WaitGroup
	for range min(4, len(sample.assigned)) {
		wg.Go(func() {
			for scope := range scopes {
				if batch.Err() != nil {
					missed.Add(1)
					continue
				}
				if err := e.Store.ReportWorker(batch, scope, slots, sample.assigned[scope]); err != nil {
					missed.Add(1)
				}
			}
		})
	}
	wg.Wait()
	if ctx.Err() == nil && missed.Load() > 0 {
		slog.Warn("worker process check-ins incomplete", "missed", missed.Load())
	}
}
