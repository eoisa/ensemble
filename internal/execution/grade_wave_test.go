package execution

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/sandbox"
	"github.com/eoisa/ensemble/internal/workset"
)

// Release all results together, independently of the distribution of
// checker completion times. This measures settlement only. It is not a
// capacity trial. Each engine has its own identity, worker queue, PostgreSQL
// pool and writer scheduler. The engines share one Go process.
func TestGradeWave(t *testing.T) {
	size := os.Getenv("ENSEMBLE_SETTLEMENT_TEST")
	var delay time.Duration
	switch size {
	case "stop-held", "stop-held-large":
		delay = 11 * time.Second
		size = strings.Replace(size, "-held", "", 1)
	case "stop-cancel":
		delay = 16 * time.Second
		size = "stop"
	}
	stopping := size == "stop" || size == "stop-large"
	if size == "stop" {
		size = "small"
	}
	if size == "stop-large" {
		size = "large"
	}
	db := os.Getenv("ENSEMBLE_DATABASE_URL")
	if (size != "small" && size != "wide" && size != "large" && size != "sustained") || testing.Short() {
		t.Skip("use make settlement, settlement-wide, settlement-large or settlement-sustained")
	}
	if !strings.Contains(db, "dbname=ensemble_drill_") {
		t.Fatal("requires a fresh disposable database")
	}
	pools, slots, ticks := 4, 320, 24
	if size == "wide" {
		pools, slots, ticks = 20, 320, 48
	}
	if size == "large" {
		pools, slots, ticks = 20, 1400, 64
	}
	if size == "sustained" {
		pools, slots, ticks = 20, 1400, 192
	}
	workers := pools * slots
	total := 64 * ticks * ticks * ticks
	const seconds = 600
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Minute)
	defer cancel()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	s, err := core.Open(ctx, db)
	must(err)
	defer s.Pool.Close()
	raw, err := os.ReadFile("../../web/public/private-policy.ndjson")
	must(err)
	expanded := strings.NewReplacer(`"jobs":16`, fmt.Sprintf(`"jobs":%d`, workers),
		`"cases":4096`, fmt.Sprintf(`"cases":%d`, total),
		`"range":[1,4]`, fmt.Sprintf(`"range":[1,%d]`, ticks),
		`"jobSeconds":60`, fmt.Sprintf(`"jobSeconds":%d`, seconds))
	input, err := workset.Parse(strings.NewReader(expanded.Replace(string(raw))))
	must(err)
	manifest := input.Manifest()
	if manifest.Jobs != workers || manifest.Cases != total || manifest.JobSeconds != seconds {
		t.Fatal("workload differs from plan")
	}
	digest, err := sandbox.PolicyDigest()
	must(err)
	evaluator, err := sandbox.OpenEvaluator(ctx, config.Evaluator{Engine: workset.PolicyEngine, Digest: digest})
	must(err)
	defer evaluator.Close()
	p := core.Principal{Scope: core.Scope{Tenant: core.ID("returns"), Space: "product"}, User: "owner"}
	must(s.Provision(ctx, p.Scope, core.Workspace{ID: p.Space, Name: "Example", Budget: 5_000_000, MaxWorkers: workers, AllowLarge: true}, []core.Member{{ID: p.User, Name: "Example owner", Role: "admin"}}))
	var mid string
	must(s.Write(ctx, p, func(tx *core.Tx) error {
		src, err := tx.ImportCorpus(input)
		if err != nil {
			return err
		}
		r, err := tx.Create(core.NewMission{Mode: core.Evaluation, Binding: "test-profile", Goal: "Check access", Snapshot: src.ID, Evaluator: digest, EvaluationEngine: workset.PolicyEngine, MatrixID: manifest.Digest, MatrixLimits: workset.MatrixLimits{Cases: total, JobSeconds: seconds, WorkerSeconds: workers * seconds}})
		mid = r.ID
		return err
	}))
	snapshot := func() core.Detail {
		var d core.Detail
		must(s.View(ctx, p, func(tx *core.Tx) error { var err error; d, err = tx.Detail(mid); return err }))
		return d
	}
	for at := 16; at < workers; {
		at = min(core.NextWorkerLimit(at), workers)
		var id string
		must(s.Write(ctx, p, func(tx *core.Tx) error {
			r, err := tx.CommandMission(mid, core.Control{Action: "scale", Revision: 1, Generation: 1, Proposed: int64(at), OptIn: true, Text: "Bounded settlement exercise"})
			id = r.ID
			return err
		}))
		must(s.Write(ctx, p, func(tx *core.Tx) error {
			d, err := tx.Detail(mid)
			if err != nil {
				return err
			}
			for _, question := range d.Decisions {
				if question.ID == id && question.Proposed == int64(at) {
					_, err = tx.Respond(id, core.Response{Accept: true, Digest: question.Digest})
					return err
				}
			}
			return core.ErrInvalid
		}))
	}
	var trace waveTrace
	defer trace.report(t)
	var engines []*Engine
	var free []func()
	for range pools {
		store, err := core.Open(ctx, db+" pool_max_conns=2")
		must(err)
		cfg := store.Pool.Config()
		store.Pool.Close()
		cfg.ConnConfig.Tracer = &trace
		store.Pool, err = pgxpool.NewWithConfig(ctx, cfg)
		must(err)
		defer store.Pool.Close()
		e := &Engine{Store: store, Slots: slots, Scopes: []core.Scope{p.Scope}, Dispatch: evaluator.Run, Pricing: func(_ core.Scope, m core.Mission, x core.Task) (core.Quote, error) { return m.CorpusQuote(x) }}
		engines = append(engines, e)
		for range submittingGrades {
			free = append(free, e.grades.acquire(ctx, p.Scope))
		}
	}
	release := func() {
		for _, unlock := range free {
			unlock()
		}
		free = nil
	}
	queue := func() int {
		n := 0
		for _, e := range engines {
			e.grades.mu.Lock()
			if lane := e.grades.lanes[p.Scope]; lane != nil {
				n += lane.entrants
			}
			e.grades.mu.Unlock()
		}
		return n - len(free)
	}
	run, stop := context.WithCancel(ctx)
	var wg sync.WaitGroup
	defer func() { stop(); release(); wg.Wait() }()
	began := time.Now()
	if stopping {
		checkFailedReturns(t, run, stop, &wg, engines, s, p, mid, snapshot, workers, &trace, delay)
		return
	}
	for _, e := range engines {
		wg.Go(func() { e.Run(run) })
	}
	until := func(reason string, check func() bool) {
		t.Helper()
		last := time.Now()
		for !check() {
			if time.Since(last) > 10*time.Second {
				last = time.Now()
				d := snapshot()
				t.Logf("%s · %s · %d waiting, %d leased, %d accepted", reason, time.Since(began).Round(time.Millisecond), queue(), d.Counts.Leased, d.Counts.Accepted)
				if d.Mission.State == "delivered" && reason == "settling" && queue() == 0 {
					return
				}
				if d.Mission.Terminal() || d.Mission.State == "blocked" {
					t.Fatalf("early stop %s · %s", d.Mission.State, d.Mission.Result)
				}
			}
			if ctx.Err() != nil {
				t.Fatalf("%s · %v", reason, ctx.Err())
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	until("admitting", func() bool { return queue() == workers })
	d := snapshot()
	if d.Counts.Leased != workers || d.Mission.Tally != nil && d.Mission.Tally.Jobs != 0 || d.Mission.MatrixRetries != 0 {
		t.Fatal("unexpected work before release", d.Counts)
	}
	t.Logf("Held %d completed jobs across %d pools after %s", workers, pools, time.Since(began))
	trace.record.Store(true)
	start := time.Now()
	release()
	until("settling", func() bool {
		if queue() != 0 {
			return false
		}
		return snapshot().Mission.Terminal()
	})
	elapsed := time.Since(start)
	trace.record.Store(false)
	stop()
	wg.Wait()
	final := snapshot()
	if final.Mission.State != "delivered" || final.Mission.Tally == nil || final.Mission.Tally.Jobs != workers ||
		final.Mission.Tally.Passed != total || final.Mission.Tally.Cases != total || final.Mission.Spent != 0 ||
		final.Mission.Held != 0 || final.Counts.Leased != 0 || final.Mission.MatrixRetries != 0 {
		t.Fatal("incorrect settlement", final.Mission.State, final.Mission.Tally)
	}
	// A check shorter than the uncertainty in its two clock samples
	// can receive a grade while contributing zero activity. The activity API
	// must validate exactly the rows actually inserted for settled attempts.
	var activity core.Activity
	must(s.View(ctx, p, func(tx *core.Tx) error {
		var err error
		activity, err = tx.Activity(final.Mission)
		return err
	}))
	// Each coordinator and the root split work once and reduce it once.
	expected := workers + 2*(final.Counts.Accepted-workers)
	if trace.batches < 1 || trace.observations > trace.batches || trace.timings["proof"].calls != 1 {
		t.Fatalf("unbounded evidence writes or repeated proof (%d grades in %d writes, %d observation writes, %d proofs)", trace.grades, trace.batches, trace.observations, trace.timings["proof"].calls)
	}
	if trace.grades != int64(workers) || activity.Settled != expected || activity.Recorded != activity.TestAttempts ||
		int64(activity.Recorded) != trace.rows || trace.rows > trace.grades {
		t.Fatalf("inconsistent grades (%d), settlements (%d of %d), observations (%d), activity (%d)", trace.grades, activity.Settled, expected, trace.rows, activity.Recorded)
	}
	t.Logf("Independent receipt read · %d settlements including planners, %d timed checks of %d grades", activity.Settled, activity.TestAttempts, workers)
	t.Logf("Settled all %d jobs over %d cases in %s, zero retries and no charge", workers, total, elapsed)
}

func (trace *waveTrace) report(t *testing.T) {
	t.Logf("Database · %d grade statements, %d observation statements · exclusive %s · shared %s", trace.batches, trace.observations, describeLock(trace.exclusive), describeLock(trace.shared))
	// Client times across connections overlap. The sum is not wall time.
	var categories []string
	for k := range trace.timings {
		categories = append(categories, k)
	}
	slices.Sort(categories)
	for _, k := range categories {
		s := trace.timings[k]
		t.Logf("Query %s · %d calls · cumulative %s · max %s", k, s.calls, s.elapsed.Round(time.Millisecond), s.longest.Round(time.Microsecond))
	}
}

// Observe queries only at the worker client. Never record arguments,
// SQL strings or customer data. A lock request includes the network trip
// and scope initialization. It excludes time before SQL dispatch.
type statementCost struct {
	calls            int
	elapsed, longest time.Duration
}
type waveTrace struct {
	timings                             map[string]statementCost
	mu                                  sync.Mutex
	record                              atomic.Bool
	shared, exclusive                   []time.Duration
	observations, rows, batches, grades int64
}
type traceWave struct {
	kind    string
	started time.Time
}
type waveContext struct{}

func (t *waveTrace) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	if !t.record.Load() {
		return ctx
	}
	kind := ""
	switch {
	case strings.Contains(d.SQL, "SELECT ensemble.fence_work("):
		kind = "fence"
	case strings.Contains(d.SQL, "pg_advisory_xact_lock_shared($3::int"):
		kind = "shared"
	case strings.Contains(d.SQL, "pg_advisory_xact_lock($3::int"):
		kind = "exclusive"
	case strings.Contains(d.SQL, "INSERT INTO ensemble.observations("):
		kind = "observations"
	case strings.Contains(d.SQL, "INSERT INTO ensemble.corpus_grades("):
		kind = "grades"
	case strings.Contains(d.SQL, "FROM ensemble.corpus_grades g"):
		kind = "proof"
	case strings.Contains(d.SQL, "FROM ensemble.live_leases") || strings.Contains(d.SQL, "JOIN ensemble.live_leases"):
		kind = "lease_read"
	case strings.Contains(d.SQL, "FROM ensemble.live_tasks") || strings.Contains(d.SQL, "JOIN ensemble.live_tasks"):
		kind = "task_read"
	case strings.Contains(d.SQL, "ensemble.pending_child("):
		kind = "parent_wakeup"
	case strings.Contains(d.SQL, "UPDATE ensemble.tasks") || strings.Contains(d.SQL, "INSERT INTO ensemble.tasks"):
		kind = "task_write"
	case strings.Contains(d.SQL, "INSERT INTO ensemble.events"):
		kind = "events"
	case strings.Contains(d.SQL, "INSERT INTO ensemble.expenses"):
		kind = "expenses"
	case strings.Contains(d.SQL, "ensemble.missions"):
		kind = "missions"
	case strings.Contains(d.SQL, "ensemble.live_leases"):
		kind = "leases"
	case d.SQL == "begin" || d.SQL == "commit" || d.SQL == "rollback":
		kind = "transaction"
	default:
		kind = "other"
	}
	return context.WithValue(ctx, waveContext{}, traceWave{kind, time.Now()})
}
func (t *waveTrace) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryEndData) {
	q, ok := ctx.Value(waveContext{}).(traceWave)
	if !ok {
		return
	}
	if d.Err != nil {
		q.kind += "_failed"
	}
	elapsed := time.Since(q.started)
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.timings == nil {
		t.timings = map[string]statementCost{}
	}
	stat := t.timings[q.kind]
	stat.calls++
	stat.elapsed += elapsed
	stat.longest = max(stat.longest, elapsed)
	t.timings[q.kind] = stat
	switch q.kind {
	case "observations":
		t.observations++
		t.rows += d.CommandTag.RowsAffected()
	case "grades":
		t.batches++
		t.grades += d.CommandTag.RowsAffected()
	case "exclusive":
		t.exclusive = append(t.exclusive, elapsed)
	case "shared":
		t.shared = append(t.shared, elapsed)
	}
}
func describeLock(times []time.Duration) string {
	if len(times) == 0 {
		return "no samples"
	}
	slices.Sort(times)
	return fmt.Sprintf("%d samples, p95 %s, max %s", len(times), times[(len(times)*95-1)/100].Round(time.Microsecond), times[len(times)-1].Round(time.Microsecond))
}

// Exercise the real dispatch gate, settlement, recall and return paths.
// The adapter returns an injected permanent failure after all approvals.
// No successful check or activity credit belongs to this experiment.
func checkFailedReturns(t *testing.T, run context.Context, stop context.CancelFunc, wg *sync.WaitGroup, engines []*Engine, s *core.Store, p core.Principal, mid string, snapshot func() core.Detail, workers int, trace *waveTrace, delay time.Duration) {
	t.Helper()
	const reason = "Injected simultaneous matrix deadline"
	var held atomic.Int64
	gate := make(chan struct{})
	for _, engine := range engines {
		perform := engine.Dispatch
		engine.Dispatch = func(ctx context.Context, j core.Job, approve core.DispatchGate) core.Outcome {
			if !j.MatrixClock() {
				return perform(ctx, j, approve)
			}
			if err := approve(nil); err != nil {
				return core.Outcome{Failure: "dispatch gate refused"}
			}
			held.Add(1)
			select {
			case <-ctx.Done():
				return core.Outcome{Failure: "checker canceled before release"}
			case <-gate:
				return core.Outcome{Failure: reason}
			}
		}
		wg.Go(func() { engine.Run(run) })
	}
	for held.Load() < int64(workers) {
		select {
		case <-run.Done():
			t.Fatal("admission", run.Err(), held.Load())
		case <-time.After(100 * time.Millisecond):
			if m := snapshot().Mission; m.State != "running" {
				t.Fatal("early stop", m.State, m.Result)
			}
		}
	}
	if d := snapshot(); d.Counts.Leased != workers || held.Load() != int64(workers) || d.Mission.State != "running" {
		t.Fatal("unexpected admission", held.Load(), d.Counts)
	}
	var start time.Time
	release := func() {
		start = time.Now()
		trace.record.Store(true)
		close(gate)
	}
	if delay > 0 {
		// Hold the same workspace writer through the first ten seconds of
		// terminal accounting. The barrier opens only after lock acquisition.
		if err := s.Write(run, p, func(tx *core.Tx) error {
			release()
			// Read from the same transaction halfway through. Only the worker
			// queries should time out, never the deliberately slow writer.
			for i := range 2 {
				select {
				case <-time.After(delay / 2):
				case <-run.Done():
					return run.Err()
				}
				if i == 0 {
					if _, err := tx.Mission(mid); err != nil {
						return err
					}
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		t.Logf("Released workspace after %s", time.Since(start))
	} else {
		release()
	}
	var recall core.Recall
	for {
		d := snapshot()
		if d.Mission.State == "blocked" {
			if err := s.View(run, p, func(tx *core.Tx) error {
				var err error
				recall, err = tx.Recall(mid, d.Mission.LastRecall, "")
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if recall.Returned == workers-1 {
				break
			}
		}
		if time.Since(start) > 45*time.Second || run.Err() != nil {
			t.Fatalf("unconfirmed work after %v: %s %d of %d returned for %d admissions", time.Since(start), d.Mission.State, recall.Returned, recall.Assigned, workers)
		}
		time.Sleep(50 * time.Millisecond)
	}
	elapsed := time.Since(start)
	trace.record.Store(false)
	stop()
	wg.Wait()
	t.Logf("Stop visible with all returns after %s including any writer hold", elapsed)
	d := snapshot()
	m := d.Mission
	if m.State != "blocked" || m.Result != reason || m.Held != 0 || m.Spent != 0 || m.MatrixRetries != 0 || m.Partial != nil ||
		d.Counts.Leased != 0 || d.Counts.Accepted != 0 || m.Tally != nil && m.Tally.Jobs != 0 || trace.grades != 0 ||
		recall.Assigned != workers-1 || recall.Returned != recall.Assigned || recall.EarlierMissing != 0 ||
		recall.UnknownBills != 0 || recall.UnknownEffects != 0 || recall.AtRisk != 0 || recall.LastReturn == nil {
		t.Fatalf("unexpected settlement %s %s, %+v, %d of %d returned", m.State, m.Result, d.Counts, recall.Returned, recall.Assigned)
	}
	t.Logf("One blocking result, all %d other returns in %s, %d exclusive locks, no grades or retries", recall.Returned, recall.LastReturn.Sub(recall.StartedAt), len(trace.exclusive))
	if delay > 15*time.Second && trace.timings["exclusive_failed"].calls == 0 {
		t.Fatal("did not exercise a cancelled write")
	}
	if delay > 0 && len(trace.exclusive) > 8*len(engines)+32 {
		t.Errorf("excessive writer fan-out after delay: %d locks for %d engines", len(trace.exclusive), len(engines))
	}
}
