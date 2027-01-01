package execution

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/observed"
)

type Engine struct {
	batch         collector
	returns       collector
	stops         matrixStops
	grades        gradeWindow
	watches       watchers
	Store         *core.Store
	Scopes        []core.Scope
	Slots         int
	ReportWorkers bool
	Pricing       core.Pricing
	Pool          core.AssignmentPool
	// Dispatch prepares the exact request, then calls the one-use gate
	// immediately before the model or isolated checker. Perform is for
	// fixed local policies and test workloads with no model transport.
	Dispatch func(context.Context, core.Job, core.DispatchGate) core.Outcome
	Perform  func(context.Context, core.Job) core.Outcome
	Publish  func(context.Context, core.Dispatch) core.Result
	Delay    time.Duration
	Signal   chan struct{}
	Hints    chan core.Scope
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
	if !e.ReportWorkers {
		runPool(ctx, e.Scopes, slots, e.Signal, e.Hints, e.pick)
		return
	}
	samples := make(chan processSample, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for sample := range samples {
			if ctx.Err() == nil {
				e.reportWorkers(ctx, slots, sample)
			}
		}
	}()
	runWithSamples(ctx, e.Scopes, slots, e.Signal, e.Hints, e.pick, samples)
	close(samples)
	<-done
}
func (e *Engine) pick(ctx context.Context, scope core.Scope, limit int) ([]func() error, error) {
	if e.Store.HandlesPublication() {
		d, err := e.Store.NextEffect(ctx, scope)
		if err == nil {
			return []func() error{func() error {
				call, cancel := context.WithTimeout(ctx, 60*time.Second)
				defer cancel()
				var r core.Result
				if d.Mission.Mode == core.Local {
					r = LocalPublish(d)
				} else if e.Publish != nil {
					leave := e.watches.join(scope, d.Mission, true, func(error) { cancel() }, e.Store.Revoked)
					r = e.Publish(call, d)
					leave()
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
	}
	if !e.Store.HandlesTasks() {
		return nil, core.ErrIdle
	}
	jobs, err := e.Store.ClaimBatchFor(ctx, scope, e.price, limit, e.Pool)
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
	limit := 3 * time.Minute
	if j.Mission.Mode == core.Evaluation && j.Task.Pack != nil {
		if m := j.Mission.Corpus; m != nil && m.Matrix != "" && m.ValidSize() {
			limit = time.Duration(m.JobSeconds) * time.Second
		}
	}
	deadline, stop := context.WithTimeout(ctx, limit)
	defer stop()
	call, cancel := context.WithCancelCause(deadline)
	defer cancel(nil)
	var progress func() int
	if j.Matrix != nil && j.Task.Pack != nil {
		call, progress = observed.TrackPages(call)
	}
	var clock observed.Sample
	var gated bool
	var gateErr error
	authorize := func(request *core.ModelRequest) error {
		if gated {
			return core.ErrStale
		}
		gated = true
		issued := j
		issued.Request = request
		gateErr = e.persist(call, issued, nil, &clock)
		return gateErr
	}
	local := j.Mission.Mode == core.Local && j.Mission.LocalModel == ""
	if local || e.Dispatch == nil {
		if err := authorize(nil); err != nil {
			return e.rejectedGate(ctx, j, err)
		}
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
				renewal := j
				if progress != nil {
					renewal.PageCases = progress()
				}
				if err := e.persist(call, renewal, nil, nil); err != nil {
					reason := observed.ErrRenewal
					if err == observed.ErrRenewalTimeout && call.Err() == nil {
						reason = observed.ErrRenewalTimeout
					}
					cancel(reason)
					return
				}
			}
		}
	}()
	var out core.Outcome
	if local {
		if e.Delay > 0 {
			select {
			case <-time.After(e.Delay):
			case <-call.Done():
			}
		}
		out = Local(call, j)
	} else if e.Dispatch != nil {
		leave := e.watches.join(j.Scope, j.Mission, false, cancel, e.Store.Revoked)
		out = e.Dispatch(call, j, authorize)
		if gated && gateErr == nil {
			if release := e.admitGrade(call, j, out); release != nil {
				defer release()
			}
		}
		leave()
	} else if e.Perform != nil {
		out = e.Perform(call, j)
	} else {
		out = core.Outcome{Failure: "No approved provider"}
	}
	cancel(nil)
	<-done
	if gateErr != nil {
		return e.rejectedGate(ctx, j, gateErr)
	}
	// Preparation errors can close an unsent job at zero cost. Never allow
	// an adapter to commit a result without first passing the gate.
	if !gated && (out.Failure == "" || out.Charge != 0 || out.Uncertain || out.Reference != "" || out.Throttle != nil) {
		return core.ErrInvalid
	}
	// A renewal or control read can lose a race with a large stop before
	// the watch sees it. Only a committed receipt for this exact input can
	// skip normal settlement. A rollback must still take the ordinary path.
	if canConfirmOnly(context.Cause(call), j, out) && e.confirmReturn(ctx, j) == nil {
		return core.ErrStale
	}
	out.Clock = clock
	write := func(end context.Context) error { return e.persist(end, j, &out, nil) }
	// A synchronized checker deadline can otherwise create thousands
	// of concurrent, exclusive writes against a single workspace.
	if gated && e.Slots > 1 && canJoinMatrixStop(j, out) {
		return e.stops.settle(j, func() error { return e.confirmReturn(ctx, j) }, func() error { return recordMatrixStop(ctx, write) })
	}
	end, finish := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer finish()
	return write(end)
}

func freeReturn(j core.Job, out core.Outcome) bool {
	return j.Reservation == 0 && strings.HasPrefix(j.Task.Provider, "local/") && out.Charge == 0 &&
		!out.Uncertain && out.Throttle == nil && out.Reference == "" && out.Input == 0 && out.Output == 0
}

func canConfirmOnly(cause error, j core.Job, out core.Outcome) bool {
	if !freeReturn(j, out) {
		return false
	}
	if errors.Is(cause, observed.ErrRevoked) {
		return true
	}
	return j.MatrixClock() && (errors.Is(cause, observed.ErrRenewal) ||
		errors.Is(cause, observed.ErrRenewalTimeout) || errors.Is(cause, observed.ErrControlRead) || errors.Is(cause, observed.ErrControlTimeout))
}
