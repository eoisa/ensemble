package execution

import (
	"context"
	"sync"

	"github.com/eoisa/isa-harness/internal/core"
)

// Admit two full receipt batches per workspace per process. A checker
// can finish thousands of jobs in a short burst. Stop its observation
// clock before this queue, keep the existing lease and revocation checks
// while waiting, then use the usual bounded result transaction. A slot
// does not authorize dispatch, renewal, spending or completion.
const submittingGrades = 2 * core.MaxBatch

type gradeWindow struct {
	mu    sync.Mutex
	lanes map[core.Scope]*gradeLane
}
type gradeLane struct {
	entrants int
	queue    chan struct{}
}

func (w *gradeWindow) acquire(ctx context.Context, s core.Scope) func() {
	if ctx.Err() != nil {
		return nil
	}
	w.mu.Lock()
	lane := w.lanes[s]
	if lane == nil {
		if w.lanes == nil {
			w.lanes = make(map[core.Scope]*gradeLane)
		}
		lane = &gradeLane{queue: make(chan struct{}, submittingGrades)}
		w.lanes[s] = lane
	}
	lane.entrants++
	w.mu.Unlock()
	leave := func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		lane.entrants--
		if lane.entrants == 0 {
			delete(w.lanes, s)
		}
	}
	select {
	case lane.queue <- struct{}{}:
		return func() { <-lane.queue; leave() }
	case <-ctx.Done():
		leave()
		return nil
	}
}

func (e *Engine) admitGrade(ctx context.Context, j core.Job, r core.Outcome) func() {
	if e.Slots <= submittingGrades || !j.MatrixClock() || r.Action.Kind != "grade" || r.Grade == nil ||
		r.Failure != "" || r.Uncertain || r.Throttle != nil || r.Charge != 0 {
		return nil
	}
	return e.grades.acquire(ctx, j.Scope)
}
