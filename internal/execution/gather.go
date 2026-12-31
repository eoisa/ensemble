package execution

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/observed"
)

// The first caller owns this short-lived group. No background flush loop or
// detached work survives engine shutdown. Callers keep their job immutable
// until the pass returns. Only findings and protected grades can settle in groups.
type gatherKey struct {
	scope       core.Scope
	mission     string
	generation  int
	reporting   bool
	preflight   bool
	matrixGrade bool
	matrixStart bool
	largeClock  bool
	stopped     bool
}

type gathering struct {
	sample     observed.Sample
	jobs       []core.Job
	outcomes   []core.Outcome
	full, done chan struct{}
	err        error
}

type collector struct {
	mu     sync.Mutex
	groups map[gatherKey]*gathering
}

func (c *collector) join(key gatherKey, j core.Job, r *core.Outcome) (*gathering, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.groups == nil {
		c.groups = map[gatherKey]*gathering{}
	}
	group := c.groups[key]
	first := group == nil
	if first {
		group = &gathering{full: make(chan struct{}), done: make(chan struct{})}
		c.groups[key] = group
	}
	group.jobs = append(group.jobs, j)
	if r != nil {
		group.outcomes = append(group.outcomes, *r)
	}
	limit := core.MaxBatch
	if key.largeClock && !key.reporting && !key.preflight {
		limit = core.MaxClockBatch
	}
	if key.stopped {
		limit = core.MaxReturnBatch
	}
	if len(group.jobs) == limit {
		delete(c.groups, key)
		close(group.full)
	}
	return group, first
}

// At 500 busy slots, evenly staggered renewals arrive 20 ms apart.
// A 32-job batch fills in 620 ms. A burst of completed matrix jobs
// has different timing. Their observation clocks have already stopped.
// Group only free, successful checker receipts, separately from renewals,
// preflight calls, findings, paid returns and stop acknowledgments.
func (k gatherKey) window(slots int) time.Duration {
	if k.stopped && slots >= core.MaxReturnBatch {
		return 10 * time.Millisecond
	}
	// Gather one free matrix dispatch wave before requesting permission.
	// The measurement clock starts after this window. A full batch or
	// cancellation still closes it immediately.
	if k.matrixStart && k.preflight && !k.reporting && slots >= core.MaxBatch {
		return 20 * time.Millisecond
	}
	if k.matrixGrade && k.reporting && !k.preflight && slots >= core.MaxBatch {
		return 500 * time.Millisecond
	}
	if !k.preflight && !k.reporting && slots >= core.MaxBatch {
		return 750 * time.Millisecond
	}
	return 250 * time.Microsecond
}

func (c *collector) seal(ctx context.Context, key gatherKey, g *gathering, slots int) {
	timer := time.NewTimer(key.window(slots))
	defer timer.Stop()
	select {
	case <-g.full:
	case <-ctx.Done():
	case <-timer.C:
	}
	c.mu.Lock()
	if c.groups[key] == g {
		delete(c.groups, key)
	}
	c.mu.Unlock()
}

// A caller that has just finished its work must be able to flush the
// current pass. Wait for the pass before any receipt can reuse its job.
// A late cancellation must never close a newer group on the same key.
func (c *collector) wait(ctx context.Context, key gatherKey, g *gathering) {
	select {
	case <-g.done:
		return
	case <-ctx.Done():
		c.mu.Lock()
		if c.groups[key] == g {
			delete(c.groups, key)
			close(g.full)
		}
		c.mu.Unlock()
		<-g.done
	}
}

// The PostgreSQL driver wraps context deadlines. Accept a single chain
// ending in our own timeout. Joined or unrelated errors (in particular
// denials and stale leases) cannot request a retry.
func hostDeadline(clock, err error) bool {
	if clock != context.DeadlineExceeded {
		return false
	}
	if err == nil {
		return true
	}
	for ; err != nil; err = errors.Unwrap(err) {
		if err == context.DeadlineExceeded {
			return true
		}
	}
	return false
}

func (e *Engine) renew(ctx context.Context, jobs []core.Job) error {
	call, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	err := e.Store.RenewBatch(call, jobs)
	if ctx.Err() == nil && hostDeadline(call.Err(), err) {
		return observed.ErrRenewalTimeout
	}
	return err
}

func (e *Engine) persist(ctx context.Context, j core.Job, r *core.Outcome, sample *observed.Sample) error {
	single := func() error {
		if r == nil {
			if sample == nil {
				return e.renew(ctx, []core.Job{j})
			}
			at, err := e.Store.CheckIn(ctx, []core.Job{j})
			*sample = at
			return err
		}
		return e.Store.Complete(ctx, j, *r)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	graded := j.Mission.Mode == core.Evaluation && r != nil && r.Action.Kind == "grade"
	if e.Slots < 2 || r != nil && (!graded && r.Action.Kind != "report" || r.Failure != "" || r.Uncertain) {
		return single()
	}
	k := gatherKey{scope: j.Scope, mission: j.Mission.ID, generation: j.Mission.Generation, reporting: r != nil, preflight: sample != nil,
		matrixStart: sample != nil && r == nil && j.MatrixClock(),
		largeClock:  sample == nil && r == nil && j.MatrixClock() && e.Slots >= core.MaxClockBatch,
		matrixGrade: graded && j.Matrix != nil && j.Reservation == 0 && r.Charge == 0 && r.Throttle == nil}
	g, first := e.batch.join(k, j, r)
	if first {
		e.batch.seal(ctx, k, g, e.Slots)
		if len(g.jobs) == 1 {
			g.err = single()
		} else if r == nil && sample == nil {
			g.err = e.renew(context.WithoutCancel(ctx), g.jobs)
		} else {
			// A cancelling sibling must not cancel another worker's receipt. Keep
			// the shared transaction shorter than either the lease or receipt timeout.
			call, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			if r == nil {
				g.sample, g.err = e.Store.CheckIn(call, g.jobs)
			} else if graded {
				g.err = e.Store.CompleteGrades(call, g.jobs, g.outcomes)
			} else {
				g.err = e.Store.CompleteReports(call, g.jobs, g.outcomes)
			}
			cancel()
		}
		close(g.done)
	} else {
		e.batch.wait(ctx, k, g)
	}
	if sample != nil && len(g.jobs) > 1 {
		*sample = g.sample
	}
	if r == nil && ctx.Err() != nil {
		return ctx.Err()
	}
	// When all the starts or renewals were fenced together, falling back
	// to thousands of individual writes only delays the human stop.
	if r == nil && errors.Is(g.err, core.ErrGroupStale) {
		return g.err
	}
	// Retry only explicit precondition failures. An ambiguous database commit
	// cannot justify another call to a provider. Settle late bills individually.
	if len(g.jobs) > 1 && (errors.Is(g.err, core.ErrStale) || errors.Is(g.err, core.ErrInvalid) ||
		errors.Is(g.err, core.ErrConflict) || errors.Is(g.err, core.ErrLimit)) {
		return single()
	}
	return g.err
}

// Collect only proofs that the local adapter returned. This collector is
// independent of renewal, preflight and all forms of settlement.
func (e *Engine) confirmReturn(ctx context.Context, j core.Job) error {
	// An early stop hint can precede commit of a large recall. This
	// deadline covers recording proof *after* the adapter has left.
	// No dispatch, clock renewal or held expense is possible here.
	call, cancel := context.WithTimeout(context.WithoutCancel(ctx), core.Lease)
	defer cancel()
	if e.Slots < 2 {
		return e.Store.ReturnRecalled(call, []core.Job{j})
	}
	k := gatherKey{scope: j.Scope, mission: j.Mission.ID, generation: j.Mission.Generation, reporting: true, stopped: true}
	g, first := e.returns.join(k, j, nil)
	if first {
		e.returns.seal(call, k, g, e.Slots)
		g.err = e.Store.ReturnRecalled(call, g.jobs)
		close(g.done)
	} else {
		e.returns.wait(call, k, g)
	}
	if len(g.jobs) > 1 && errors.Is(g.err, core.ErrStale) {
		return e.Store.ReturnRecalled(call, []core.Job{j})
	}
	return g.err
}

func (e *Engine) rejectedGate(ctx context.Context, j core.Job, err error) error {
	// A denied gate cannot start a call. A missing receipt is safer than
	// inferring that a process returned from an elapsed lease.
	if errors.Is(err, core.ErrStale) || errors.Is(err, context.Canceled) {
		_ = e.confirmReturn(ctx, j)
	}
	return err
}
