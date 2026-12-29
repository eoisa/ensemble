package execution

import (
	"context"
	"errors"
	"time"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/observed"
)

type Engine struct {
	batch   collector
	Store   *core.Store
	Scopes  []core.Scope
	Slots   int
	Pricing core.Pricing
	Perform func(context.Context, core.Job) core.Outcome
	Publish func(context.Context, core.Dispatch) core.Result
	Delay   time.Duration
	Signal  chan struct{}
	Hints   chan core.Scope
}

func (e *Engine) Wake() {
	select {
	case e.Signal <- struct{}{}:
	default:
	}
}
func (e *Engine) price(scope core.Scope, m core.Mission, x core.Task) (core.Quote, error) {
	if m.Mode == core.Local && m.LocalModel == "" {
		return LocalPricing(scope, m, x)
	}
	if e.Pricing == nil {
		return core.Quote{}, core.ErrDenied
	}
	return e.Pricing(scope, m, x)
}

// Hint wakes only the affected workspace. A saturated channel falls back to
// a coalesced scan. The database, never a hint, decides what may run.
func (e *Engine) Hint(scope core.Scope) {
	select {
	case e.Hints <- scope:
	default:
		e.Wake()
	}
}

func (e *Engine) Run(ctx context.Context) {
	slots := e.Slots
	if slots < 1 {
		slots = 4
	}
	runPool(ctx, e.Scopes, slots, e.Signal, e.Hints, e.pick)
}
func (e *Engine) pick(ctx context.Context, scope core.Scope, limit int) ([]func() error, error) {
	d, err := e.Store.NextEffect(ctx, scope)
	if err == nil {
		return []func() error{func() error {
			call, cancel := context.WithTimeout(ctx, 60*time.Second)
			defer cancel()
			var r core.Result
			if d.Mission.Mode == core.Local {
				r = LocalPublish(d)
			} else if e.Publish != nil {
				r = e.Publish(call, d)
			} else {
				r = core.Result{Failed: true, Detail: "External publication is disabled"}
			}
			end, done := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer done()
			return e.Store.Confirm(end, d, r)
		}}, nil
	}
	if !errors.Is(err, core.ErrIdle) {
		return nil, err
	}
	jobs, err := e.Store.ClaimBatch(ctx, scope, e.price, limit)
	if err != nil {
		return nil, err
	}
	result := make([]func() error, len(jobs))
	for i, job := range jobs {
		result[i] = func() error { return e.turn(ctx, job) }
	}
	return result, nil
}
func (e *Engine) Step(ctx context.Context, scope core.Scope) error {
	f, err := e.pick(ctx, scope, 1)
	if err != nil {
		return err
	}
	return f[0]()
}
func (e *Engine) turn(ctx context.Context, j core.Job) error {
	call, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	var clock observed.Sample
	if err := e.persist(call, j, nil, &clock); err != nil {
		return err
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(core.Lease / 3)
		defer ticker.Stop()
		for {
			select {
			case <-call.Done():
				return
			case <-ticker.C:
				if e.persist(call, j, nil, nil) != nil {
					cancel()
					return
				}
			}
		}
	}()
	var out core.Outcome
	if j.Mission.Mode == core.Local && j.Mission.LocalModel == "" {
		if e.Delay > 0 {
			select {
			case <-time.After(e.Delay):
			case <-call.Done():
			}
		}
		out = Local(call, j)
	} else if e.Perform != nil {
		out = e.Perform(call, j)
	} else {
		out = core.Outcome{Failure: "No approved provider"}
	}
	cancel()
	<-done
	end, finish := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer finish()
	out.Clock = clock
	return e.persist(end, j, &out, nil)
}
