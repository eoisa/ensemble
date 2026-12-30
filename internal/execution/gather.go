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
	scope      core.Scope
	mission    string
	generation int
	reporting  bool
	preflight  bool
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
	if len(group.jobs) == core.MaxBatch {
		delete(c.groups, key)
		close(group.full)
	}
	return group, first
}

func (c *collector) seal(key gatherKey, g *gathering) {
	timer := time.NewTimer(250 * time.Microsecond)
	defer timer.Stop()
	select {
	case <-g.full:
	case <-timer.C:
	}
	c.mu.Lock()
	if c.groups[key] == g {
		delete(c.groups, key)
	}
	c.mu.Unlock()
}

func (e *Engine) persist(ctx context.Context, j core.Job, r *core.Outcome, sample *observed.Sample) error {
	single := func() error {
		if r == nil {
			if sample == nil {
				return e.Store.RenewBatch(ctx, []core.Job{j})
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
	k := gatherKey{j.Scope, j.Mission.ID, j.Mission.Generation, r != nil, sample != nil}
	g, first := e.batch.join(k, j, r)
	if first {
		e.batch.seal(k, g)
		if len(g.jobs) == 1 {
			g.err = single()
		} else {
			// A cancelling sibling must not cancel another worker's receipt. Keep
			// the shared transaction shorter than either the lease or receipt timeout.
			call, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			if r == nil && sample == nil {
				g.err = e.Store.RenewBatch(call, g.jobs)
			} else if r == nil {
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
		<-g.done
	}
	if sample != nil && len(g.jobs) > 1 {
		*sample = g.sample
	}
	if r == nil && ctx.Err() != nil {
		return ctx.Err()
	}
	// Retry only explicit precondition failures. An ambiguous database commit
	// cannot justify another call to a provider. Settle late bills individually.
	if len(g.jobs) > 1 && (errors.Is(g.err, core.ErrStale) || errors.Is(g.err, core.ErrInvalid) ||
		errors.Is(g.err, core.ErrConflict) || errors.Is(g.err, core.ErrLimit)) {
		return single()
	}
	return g.err
}
