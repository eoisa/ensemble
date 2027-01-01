package execution

import (
	"context"
	"sync"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/eoisa/isa-harness/internal/core"
)

// Only a terminal failure of an already authorized, unbilled matrix job
// can participate. A grade, a fresh attempt and a provider receipt all
// need the full transaction for that specific job.
func canJoinMatrixStop(j core.Job, out core.Outcome) bool {
	return out.Failure != "" && !out.Retryable && out.Grade == nil && out.Action.Kind == "" &&
		(j.Task.Provider == core.PolicyChecker || j.Task.Provider == core.CorpusChecker) &&
		j.MatrixClock() && freeReturn(j, out)
}

// One worker immediately attempts the ordinary settlement. The others
// wait for that bounded write before checking the existing recall pages.
// Nothing about the write's outcome is cached or shared as authorization.
type matrixStops struct {
	mu     sync.Mutex
	active map[gatherKey]chan struct{}
}

func (s *matrixStops) enter(j core.Job) (<-chan struct{}, func()) {
	k := gatherKey{scope: j.Scope, mission: j.Mission.ID, generation: j.Mission.Generation}
	s.mu.Lock()
	defer s.mu.Unlock()
	if ch := s.active[k]; ch != nil {
		return ch, nil
	}
	if s.active == nil {
		s.active = make(map[gatherKey]chan struct{})
	}
	ch := make(chan struct{})
	s.active[k] = ch
	return nil, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.active, k)
		close(ch)
	}
}

func (s *matrixStops) settle(j core.Job, confirm, commit func() error) error {
	wait, release := s.enter(j)
	if release != nil {
		defer release()
		return commit()
	}
	<-wait
	// The sibling may have failed, rolled back or lost the reply.
	// Only positive proof for this exact input can skip settlement.
	if confirm() == nil {
		return core.ErrStale
	}
	return commit()
}

// recordMatrixStop runs after the checker and its renewal loop have
// exited. Give the failure the same accounting window as a return. A
// PostgreSQL query cancellation can roll back the first write even with
// time left. Repeat only that database write, at most once, under the
// original deadline. Complete must recheck the original input and lease.
func recordMatrixStop(ctx context.Context, write func(context.Context) error) error {
	end, finish := context.WithTimeout(context.WithoutCancel(ctx), core.Lease)
	defer finish()
	err := write(end)
	if db, ok := err.(*pgconn.PgError); ok && db.Code == "57014" && end.Err() == nil {
		return write(end)
	}
	return err
}
