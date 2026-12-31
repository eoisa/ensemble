package execution

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/observed"
	"github.com/eoisa/isa-harness/internal/workset"
)

func TestGatheringBounds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var c collector
		var wg sync.WaitGroup
		var mu sync.Mutex
		seen := map[string]bool{}
		for i := range 567 {
			wg.Go(func() {
				k := gatherKey{
					scope:      core.Scope{Tenant: fmt.Sprint(i % 2), Space: "shared"},
					mission:    fmt.Sprint(i % 3),
					generation: i % 5, reporting: i%2 == 0,
				}
				id := fmt.Sprint(i)
				j := core.Job{Scope: k.scope, Mission: core.Mission{ID: k.mission, Generation: k.generation}, Task: core.Task{ID: id}}
				var r *core.Outcome
				if k.reporting {
					r = &core.Outcome{Reference: id}
				}
				group, first := c.join(k, j, r)
				if first {
					c.seal(t.Context(), k, group, 512)
					mu.Lock()
					defer mu.Unlock()
					defer close(group.done)
					n := len(group.jobs)
					if n < 1 || n > core.MaxBatch || k.reporting && len(group.outcomes) != n || !k.reporting && len(group.outcomes) != 0 {
						t.Error("wrong group shape")
					}
					for i, j := range group.jobs {
						if j.Scope != k.scope || j.Mission.ID != k.mission || j.Mission.Generation != k.generation || seen[j.Task.ID] || k.reporting && group.outcomes[i].Reference != j.Task.ID {
							t.Error("mixed identities")
						}
						seen[j.Task.ID] = true
					}
				} else {
					c.wait(t.Context(), k, group)
				}
			})
		}
		wg.Wait()
		if len(c.groups) != 0 || len(seen) != 567 {
			t.Fatal("dropped jobs or leaked groups")
		}
	})
}

func TestStaggeredHeartbeats(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var c collector
		var wg sync.WaitGroup
		var groups []int
		var mu sync.Mutex
		const slots = 500
		key := gatherKey{mission: "staggered"}
		start := time.Now()
		for i := range slots {
			wg.Go(func() {
				due := start.Add(time.Duration(i) * (core.Lease / 3) / slots)
				time.Sleep(time.Until(due))
				g, first := c.join(key, core.Job{}, nil)
				if first {
					c.seal(t.Context(), key, g, slots)
					mu.Lock()
					groups = append(groups, len(g.jobs))
					mu.Unlock()
					close(g.done)
				} else {
					c.wait(t.Context(), key, g)
				}
				if lag := time.Since(due); lag > 750*time.Millisecond {
					t.Error("slow heartbeat", lag)
				}
			})
		}
		wg.Wait()
		if len(c.groups) != 0 || len(groups) != 16 {
			t.Fatal("batches", groups)
		}
		for i, n := range groups {
			if n != min(core.MaxBatch, slots-core.MaxBatch*i) {
				t.Fatal("wrong size", groups)
			}
		}
	})
}
func TestRenewalFlush(t *testing.T) {
	for _, leader := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			var c collector
			k := gatherKey{mission: "flush"}
			g, _ := c.join(k, core.Job{}, nil)
			if other, first := c.join(k, core.Job{}, nil); other != g || first {
				t.Fatal("not grouped")
			}
			ctx, cancel := context.WithCancel(t.Context())
			start := time.Now()
			a, b := ctx, t.Context()
			if !leader {
				a, b = b, a
			}
			go func() { c.seal(a, k, g, 500); close(g.done) }()
			go c.wait(b, k, g)
			synctest.Wait()
			if len(c.groups) != 1 {
				t.Fatal("early flush")
			}
			cancel()
			synctest.Wait()
			if len(c.groups) != 0 || !time.Now().Equal(start) {
				t.Fatal("cancellation waited for timer")
			}
			next, _ := c.join(k, core.Job{}, nil)
			c.wait(ctx, k, g)
			if c.groups[k] != next {
				t.Fatal("cancelled a later batch")
			}
			c.seal(ctx, k, next, 500)
			close(next.done)
		})
	}
	for _, k := range []gatherKey{{reporting: true}, {preflight: true}} {
		if k.window(500) > 250*time.Microsecond {
			t.Fatal("start or receipt delayed")
		}
	}
	if (gatherKey{}).window(8) > 250*time.Microsecond {
		t.Fatal("small pool delayed")
	}
}

func TestMatrixGradeCollection(t *testing.T) {
	grade := gatherKey{mission: "same", reporting: true, matrixGrade: true}
	ordinary := grade
	ordinary.matrixGrade = false
	pre := grade
	pre.preflight = true
	if grade.window(500) != 500*time.Millisecond || grade.window(16) > 250*time.Microsecond || ordinary.window(500) > 250*time.Microsecond || pre.window(500) > 250*time.Microsecond {
		t.Fatal("wrong collection policy")
	}
	var c collector
	receipt := core.Outcome{}
	g, first := c.join(grade, core.Job{}, &receipt)
	if !first {
		t.Fatal("missing first grade")
	}
	if other, first := c.join(ordinary, core.Job{}, &receipt); !first || g == other {
		t.Fatal("report mixed with grade")
	}
	for i := 1; i < core.MaxBatch; i++ {
		next, first := c.join(grade, core.Job{}, &receipt)
		if first || next != g {
			t.Fatal("split grade batch")
		}
	}
	select {
	case <-g.full:
	default:
		t.Fatal("full batch not flushed early")
	}
	next, first := c.join(grade, core.Job{}, &receipt)
	if next == g || !first || len(g.jobs) != core.MaxBatch || len(g.outcomes) != len(g.jobs) {
		t.Fatal("lost grade or oversized batch")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	c.seal(ctx, grade, next, 500)
	if len(c.groups) != 1 || c.groups[ordinary] == nil {
		t.Fatal("cancelled the wrong pass")
	}
}

func TestMatrixCheckInCollection(t *testing.T) {
	key := gatherKey{mission: "same", matrixStart: true, preflight: true}
	other := key
	other.matrixStart = false
	if key.window(32) != 20*time.Millisecond || key.window(31) != 250*time.Microsecond || other.window(500) != 250*time.Microsecond {
		t.Fatal("matrix check-in changed timing of ordinary calls")
	}
	var c collector
	g, _ := c.join(key, core.Job{}, nil)
	if ordinary, first := c.join(other, core.Job{}, nil); !first || ordinary == g {
		t.Fatal("ordinary calls sharing free gate")
	}
	for i := 1; i < core.MaxBatch; i++ {
		c.join(key, core.Job{}, nil)
	}
	select {
	case <-g.full:
	default:
		t.Fatal("full batch waiting on timer")
	}
}

func TestWideMatrixCollector(t *testing.T) {
	var c collector
	for _, k := range []gatherKey{
		{largeClock: true},
		{largeClock: true, preflight: true},
		{largeClock: true, reporting: true},
		{},
	} {
		g, first := c.join(k, core.Job{}, nil)
		if !first {
			t.Fatal("overlapping groups")
		}
		want := core.MaxBatch
		if k.largeClock && !k.preflight && !k.reporting {
			want = core.MaxClockBatch
		}
		for i := 1; i < want; i++ {
			if other, created := c.join(k, core.Job{}, nil); created || other != g {
				t.Fatal("early release", i)
			}
		}
		select {
		case <-g.full:
		default:
			t.Fatal("batch not sealed at", want)
		}
	}
}

func TestReturnGroupAndBillingBoundary(t *testing.T) {
	var c collector
	key := gatherKey{reporting: true, stopped: true}
	if key.window(128) != 10*time.Millisecond || key.window(32) > 250*time.Microsecond {
		t.Fatal("unexpected grouping delay")
	}
	first, ok := c.join(key, core.Job{}, nil)
	if !ok {
		t.Fatal("no owner")
	}
	for i := 1; i < core.MaxReturnBatch; i++ {
		if g, start := c.join(key, core.Job{}, nil); g != first || start {
			t.Fatalf("split return at %d", i)
		}
	}
	select {
	case <-first.full:
	default:
		t.Fatal("overfilled return batch")
	}
	if g, start := c.join(key, core.Job{}, nil); g == first || !start {
		t.Fatal("reused full batch")
	}
	j := core.Job{Mission: core.Mission{Mode: core.Evaluation}, Task: core.Task{Provider: core.PolicyChecker, Pack: &workset.Entry{}}, Matrix: &workset.Matrix{}}
	for _, cause := range []error{observed.ErrRevoked, observed.ErrControlTimeout, observed.ErrRenewal, observed.ErrRenewalTimeout, observed.ErrControlRead} {
		if !canConfirmOnly(cause, j, core.Outcome{}) {
			t.Fatal("missed cancellation", cause)
		}
		for _, bill := range []core.Outcome{{Charge: 1}, {Uncertain: true}, {Throttle: &core.Throttle{}}, {Reference: "upstream"}, {Input: 1}, {Output: 1}} {
			if canConfirmOnly(cause, j, bill) {
				t.Fatal("bypassed ordinary accounting", cause)
			}
		}
		paid := j
		paid.Reservation = 1
		if canConfirmOnly(cause, paid, core.Outcome{}) {
			t.Fatal("bypassed reservation")
		}
		remote := j
		remote.Task.Provider = "external/route"
		if canConfirmOnly(cause, remote, core.Outcome{}) {
			t.Fatal("bypassed remote receipt")
		}
	}
	if canConfirmOnly(context.Canceled, j, core.Outcome{}) || canConfirmOnly(nil, j, core.Outcome{}) {
		t.Fatal("ordinary completion")
	}
	j.Matrix = nil
	if canConfirmOnly(observed.ErrRenewalTimeout, j, core.Outcome{}) {
		t.Fatal("applied matrix fallback to another job")
	}
}

func TestTerminalMatrixStops(t *testing.T) {
	j := core.Job{Scope: core.Scope{Tenant: "example", Space: "product"}, Mission: core.Mission{ID: "first", Generation: 3, Mode: core.Evaluation},
		Task: core.Task{Provider: core.PolicyChecker, Pack: &workset.Entry{}}, Matrix: &workset.Matrix{}}
	terminal := core.Outcome{Failure: "checker deadline"}
	for _, provider := range []string{core.PolicyChecker, core.CorpusChecker} {
		j.Task.Provider = provider
		if !canJoinMatrixStop(j, terminal) {
			t.Fatal("failed to group", provider)
		}
	}
	for _, other := range []core.Outcome{
		{}, {Failure: "x", Retryable: true}, {Failure: "x", Charge: 1}, {Failure: "x", Reference: "remote"}, {Failure: "x", Uncertain: true},
		{Failure: "x", Throttle: &core.Throttle{}}, {Failure: "x", Input: 1}, {Failure: "x", Output: 1},
		{Failure: "x", Grade: &workset.Grade{}}, {Failure: "x", Action: core.Action{Kind: "grade"}},
	} {
		if canJoinMatrixStop(j, other) {
			t.Fatal("unsafe return", other)
		}
	}
	for _, change := range []func(*core.Job){
		func(j *core.Job) { j.Task.Provider = "external/paid" },
		func(j *core.Job) { j.Task.Provider = "local/other" },
		func(j *core.Job) { j.Reservation = 1 },
		func(j *core.Job) { j.Request = &core.ModelRequest{} },
		func(j *core.Job) { j.Matrix = nil },
		func(j *core.Job) { j.Task.Pack = nil },
		func(j *core.Job) { j.Mission.Mode = core.Local },
	} {
		other := j
		change(&other)
		if canJoinMatrixStop(other, terminal) {
			t.Fatal("non-matrix job joined")
		}
	}
	var s matrixStops
	first, release := s.enter(j)
	if first != nil || release == nil {
		t.Fatal("first failure delayed")
	}
	wait, other := s.enter(j)
	if wait == nil || other != nil {
		t.Fatal("a second writer raced")
	}
	for _, change := range []func(*core.Job){
		func(j *core.Job) { j.Scope.Tenant = "other" },
		func(j *core.Job) { j.Scope.Space = "other" },
		func(j *core.Job) { j.Mission.ID = "second" },
		func(j *core.Job) { j.Mission.Generation++ },
	} {
		independent := j
		change(&independent)
		w, done := s.enter(independent)
		if w != nil || done == nil {
			t.Fatal("unrelated work stalled")
		}
		done()
	}
	select {
	case <-wait:
		t.Fatal("premature signal")
	default:
	}
	release()
	select {
	case <-wait:
	default:
		t.Fatal("completion not signaled")
	}
	if len(s.active) != 0 {
		t.Fatal("retained stale missions")
	}
}

func TestMatrixStopRequiresAnIndividualReceipt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var s matrixStops
		j := core.Job{Mission: core.Mission{ID: "first", Generation: 3}}
		release := make(chan struct{})
		failed := make(chan error, 1)
		go func() {
			failed <- s.settle(j, func() error { t.Error("initial writer skipped"); return nil },
				func() error { <-release; return context.DeadlineExceeded })
		}()
		synctest.Wait()
		confirmed := make(chan error, 1)
		missing := make(chan error, 1)
		go func() {
			confirmed <- s.settle(j, func() error { return nil },
				func() error { t.Error("attempted to write after a confirmed return"); return nil })
		}()
		go func() {
			missing <- s.settle(j, func() error { return core.ErrStale },
				func() error { return core.ErrConflict })
		}()
		synctest.Wait()
		if len(confirmed)+len(missing) != 0 {
			t.Fatal("checked returns before the attempt to stop completed")
		}
		close(release)
		if <-failed != context.DeadlineExceeded || <-confirmed != core.ErrStale || <-missing != core.ErrConflict {
			t.Fatal("hid a failed write or dropped a return without proof")
		}
		if err := s.settle(j, func() error { t.Error("assumed a prior stop"); return nil }, func() error { return nil }); err != nil {
			t.Fatal("lingering stop", err)
		}
	})
}
