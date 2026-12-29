package core

import (
	linked "container/list"
	"context"
	"sync"
)

// All writes take a workspace row lock in PostgreSQL, including in other
// processes. Queue local contenders *before* they borrow a database connection
// so one busy workspace cannot occupy the entire pool waiting on that row.
// Authorization and the serial order across replicas still come from the DB.
type writers struct {
	mu     sync.Mutex
	active map[Scope]*workspaceQueue
}

type workspaceQueue struct {
	commands, workers linked.List
	burst             int
}

func (w *writers) enter(ctx context.Context, scope Scope, command bool) error {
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
	if command {
		lane = &q.commands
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
	// Let a human stop beat a long queue of completions. A steady stream of
	// commands must still leave room for receipts and lease heartbeats.
	const maxBurst = 4
	switch {
	case q.commands.Len() != 0 && (q.burst < maxBurst || q.workers.Len() == 0):
		q.burst++
		close(q.commands.Remove(q.commands.Front()).(chan struct{}))
	case q.workers.Len() != 0:
		q.burst = 0
		close(q.workers.Remove(q.workers.Front()).(chan struct{}))
	default:
		delete(w.active, scope)
	}
}
