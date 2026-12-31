package core

import (
	linked "container/list"
	"context"
	"sync"
)

// All writes take a workspace lock in PostgreSQL, shared only by free
// matrix clocks. Queue contenders before they borrow a database connection
// so one busy workspace cannot occupy the entire pool waiting on that row.
// Authorization and the serial order across replicas still come from the DB.
type writers struct {
	mu     sync.Mutex
	active map[Scope]*workspaceQueue
}

type workspaceQueue struct {
	interventions, commands, renewals, workers linked.List
	renewed                                    bool
	burst, urgent                              int
}

func (w *writers) enter(ctx context.Context, scope Scope, mode txMode) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	w.mu.Lock()
	q := w.active[scope]
	if q == nil {
		if w.active == nil {
			w.active = make(map[Scope]*workspaceQueue)
		}
		w.active[scope] = &workspaceQueue{}
		w.mu.Unlock()
		return nil
	}
	lane := &q.workers
	switch mode {
	case txMatrixRenew:
		lane = &q.renewals
	case txCommand:
		lane = &q.commands
	case txIntervention:
		lane = &q.interventions
	}
	ready := make(chan struct{})
	pending := lane.PushBack(ready)
	w.mu.Unlock()
	select {
	case <-ready:
		return nil
	case <-ctx.Done():
		w.mu.Lock()
		select {
		case <-ready: // Handoff raced cancellation. Give the next waiter its turn.
			w.advance(scope)
		default:
			lane.Remove(pending)
		}
		w.mu.Unlock()
		return ctx.Err()
	}
}

func (w *writers) leave(scope Scope) {
	w.mu.Lock()
	w.advance(scope)
	w.mu.Unlock()
}

func (w *writers) advance(scope Scope) {
	q := w.active[scope]
	// Stops bypass ordinary waiters. Under continuous load, guarantee
	// at least every third human turn to a normal command and every
	// fifth handoff to a worker (including receipts and heartbeats).
	const maxBurst, maxUrgent = 4, 2
	human := q.burst < maxBurst || (q.workers.Len() == 0 && q.renewals.Len() == 0)
	switch {
	case human && q.interventions.Len() != 0 && (q.urgent < maxUrgent || q.commands.Len() == 0):
		q.burst = min(maxBurst, q.burst+1)
		q.urgent = min(maxUrgent, q.urgent+1)
		close(q.interventions.Remove(q.interventions.Front()).(chan struct{}))
	case human && q.commands.Len() != 0:
		q.burst = min(maxBurst, q.burst+1)
		q.urgent = 0
		close(q.commands.Remove(q.commands.Front()).(chan struct{}))
	// Give already-running free checks an early renewal under a rush of
	// starts. Alternate worker turns when both lanes have contenders. Never
	// consume a human turn or let renewals starve stops and return receipts.
	case q.renewals.Len() != 0 && (!q.renewed || q.workers.Len() == 0):
		q.burst = 0
		q.renewed = true
		close(q.renewals.Remove(q.renewals.Front()).(chan struct{}))
	case q.workers.Len() != 0:
		q.renewed = false
		q.burst = 0
		close(q.workers.Remove(q.workers.Front()).(chan struct{}))
	default:
		delete(w.active, scope)
	}
}
