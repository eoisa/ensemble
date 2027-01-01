package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"
)

// This is a storage and control test. Rows represent synthetic resident
// workers. No model or tool work is performed and no active count is claimed.
func TestScaleFixture(t *testing.T) {
	if os.Getenv("ENSEMBLE_SCALE_TEST") != "yes" {
		t.Skip("run make scale in the disposable drill database")
	}
	s := database(t)
	p, q := seed(t, s), seed(t, s)
	control := makeMission(t, s, q, 100, false)
	small := take(t, s, q, 0)
	const samples = 1000
	observe := func() time.Duration {
		elapsed := make([]time.Duration, samples)
		for i := range elapsed {
			start := time.Now()
			err := s.View(t.Context(), q, func(tx *Tx) error {
				m, err := tx.Mission(control)
				if err != nil || m.Owner != q.User || tx.Head() == 0 {
					return errors.New("secondary projection invalid")
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			elapsed[i] = time.Since(start)
		}
		slices.Sort(elapsed)
		return elapsed[949]
	}
	baseline := observe()
	id := scaleMission(t, s, p)
	start := time.Now()
	seedTree(t, s, p, id, "running")
	seedTime := time.Since(start)
	if admission(t, s, p, 0) {
		t.Fatal("capacity overflow")
	}
	verify := func(expect int) {
		t.Helper()
		if err := s.View(t.Context(), p, func(tx *Tx) error {
			var workers, leases, total int
			tx.read("SELECT count(*) FROM ensemble.tasks WHERE mission=$1 AND data->>'state'='running'", &workers, id)
			tx.read("SELECT count(*) FROM ensemble.expenses WHERE mission=$1 AND data->>'state'='held'", &leases, id)
			tx.read("SELECT count(*) FROM ensemble.tasks WHERE mission=$1", &total, id)
			if workers != expect || leases != expect || total != 36436 {
				return fmt.Errorf("workers=%d leases=%d tasks=%d", workers, leases, total)
			}
			if _, err := tx.Mission(control); !errors.Is(err, ErrMissing) {
				return errors.New("control workload crossed customer boundary")
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	verify(35000)
	assertBoundedProjection(t, s, p, id)
	assertDeepPaging(t, s, p, id)
	var renewed []Job
	if os.Getenv("ENSEMBLE_FULL_WAVE") == "yes" {
		renewed = drillAdmissions(t, s, p, id, MaxBatch, 35000, 0)
	} else {
		drillAdmissions(t, s, p, id, 1, 128, 0)
		verify(35000)
		renewed = drillAdmissions(t, s, p, id, MaxBatch, 1024, 12000)
	}
	verify(35000)
	drillRenewals(t, s, p, id, renewed)
	verify(35000)
	assertBoundedProjection(t, s, p, id)
	preflightReads(t, p, renewed)
	skewCheck(t, p, q, renewed)
	// Exercise the secondary stop while the first tenant's reservations are full.
	start = time.Now()
	runCommand(t, s, q, control, Control{Action: "pause"})
	smallPause := time.Since(start)
	if err := s.Renew(t.Context(), small); !errors.Is(err, ErrStale) {
		t.Fatal("secondary pause failed", err)
	}
	verify(35000)
	watch := Watch{Mission: id, Revision: renewed[0].Mission.Revision, Generation: renewed[0].Mission.Generation}
	if initial, err := s.Revoked(t.Context(), p.Scope, []Watch{watch}); err != nil || len(initial) != 0 {
		t.Fatal("already stopped", err, initial)
	}
	type outcome struct {
		Elapsed time.Duration
		Err     error
	}
	finished := make(chan outcome, 1)
	launched := make(chan time.Time)
	go func() {
		begin := time.Now()
		err := s.Write(t.Context(), p, func(tx *Tx) error {
			launched <- begin
			_, err := tx.Safety(SafetyChange{Action: "freeze", Reason: "End of drill"})
			return err
		})
		finished <- outcome{time.Since(begin), err}
	}()
	var issued time.Time
	select {
	case issued = <-launched:
	case result := <-finished:
		t.Fatal("freeze failed to start", result.Err)
	case <-time.After(5 * time.Second):
		t.Fatal("control lock unavailable")
	}
	// Stagger one read per logical watcher through an ordinary poll
	// interval. These are control samples through a shared database pool.
	// None are worker returns, remote cancellations or capacity evidence.
	const clients = 70
	type probe struct {
		outcome
		Missed int
	}
	probes := make(chan probe, clients)
	for index := range clients {
		go func() {
			time.Sleep(time.Until(issued.Add(time.Duration(index+1) * 750 * time.Millisecond / clients)))
			for n := 0; ; n++ {
				stopped, err := s.Revoked(t.Context(), p.Scope, []Watch{watch})
				if err == nil && len(stopped) == 0 && n < 3 {
					time.Sleep(750 * time.Millisecond)
					continue
				}
				if err == nil && (len(stopped) != 1 || stopped[0] != watch) {
					err = errors.New("missing stop signal")
				}
				probes <- probe{outcome{time.Since(issued), err}, n}
				return
			}
		}()
	}
	parallel := observe()
	result := <-finished
	var timings []time.Duration
	beforeReturn, missed := 0, 0
	for range clients {
		v := <-probes
		if v.Err != nil {
			t.Fatal("stop hint", v.Err)
		}
		timings = append(timings, v.Elapsed)
		if v.Elapsed < result.Elapsed {
			beforeReturn++
		}
		missed += v.Missed
	}
	slices.Sort(timings)
	t.Logf("%d of %d watchers signalled before freeze returned · missed polls %d · first %v · p95 %v · last %v", beforeReturn, clients, missed, timings[0], timings[(clients*95-1)/100], timings[clients-1])
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	verify(0)
	if err := s.RenewBatch(t.Context(), renewed[:MaxBatch]); !errors.Is(err, ErrStale) {
		t.Fatal("renewal after freeze", err)
	}
	if admission(t, s, p, 0) {
		t.Fatal("post-stop admission")
	}
	t.Logf("SYNTHETIC PostgreSQL drill · 35,000 resident leases / 1,436 coordinators / 0 model calls")
	t.Logf("seed=%v first_tenant_freeze=%v second_tenant_pause=%v", seedTime, result.Elapsed, smallPause)
	t.Logf("second_tenant_reads=%d per cohort, isolated_p95=%v concurrent_p95=%v ratio=%.3f", samples, baseline, parallel, float64(parallel)/float64(baseline))
	checkRecallWave(t, s, p, id, renewed)
	impactDrill(t, s, p, id)
}

func assertBoundedProjection(t *testing.T, s *Store, p Principal, id string) {
	t.Helper()
	start := time.Now()
	d := inspect(t, s, p, id)
	b, err := json.Marshal(d)
	if err != nil || len(b) > 500000 || len(d.Tasks) != PageSize || len(d.Expenses) != PageSize || len(d.Events) > 200 || d.Counts.Total != 36436 || d.Counts.Leased != 35000 || d.Next["tasks"] == "" || d.Next["expenses"] == "" {
		t.Fatal("unbounded or incomplete projection", err, len(b), len(d.Tasks), len(d.Expenses), d.Counts)
	}
	t.Logf("Mission detail at 36,436 assignments · %d tasks, %d charges, %d events, %d bytes in %v", len(d.Tasks), len(d.Expenses), len(d.Events), len(b), time.Since(start))
}

// The last request is often smaller than a full batch. Even with extra
// ready work, the caller must consume only the requested sample.
func TestAdmissionDrillTail(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := makeMission(t, s, p, 100, false)
	complete(t, s, take(t, s, p, 0), Action{Kind: "fork", Team: []Assignment{
		{"first", "analyst", "Read the brief"}, {"second", "analyst", "Check the paths"},
	}}, 0)
	got := drillAdmissions(t, s, p, id, MaxBatch, 1, 0)
	if len(got) != 1 || take(t, s, p, 0).Task.ID == got[0].Task.ID {
		t.Fatal("expected one distinct assignment to remain ready")
	}
}

// Re-open existing assignments to exercise the actual serialized admission
// code under contention, with the account ledger full of recent activity.
func drillAdmissions(t *testing.T, s *Store, p Principal, id string, batch, n, offset int) []Job {
	if raw := os.Getenv("ENSEMBLE_ADMISSION_SAMPLES"); batch == 1 && raw != "" {
		var err error
		n, err = strconv.Atoi(raw)
		if err != nil || n < 8 || n > 5000 {
			t.Fatal("choose 8 to 5000 admission samples")
		}
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		tasks := make([]string, n)
		charges := make([]string, n)
		for i := range n {
			tasks[i] = "worker" + strconv.Itoa(i+1+offset)
			charges[i] = "attempt_" + tasks[i]
		}
		tx.exec(`UPDATE ensemble.expenses SET data=data||'{"state":"settled"}'::jsonb
       WHERE mission=$1 AND id=ANY($2)`, id, charges)
		tx.exec(`UPDATE ensemble.tasks SET data=data||'{"state":"ready"}'::jsonb WHERE mission=$1 AND id=ANY($2)`, id, tasks)
		return tx.failure
	})
	price := func(Scope, Mission, Task) (Quote, error) {
		return Quote{Provider: "local/drill", Account: "one-provider", Tokens: 1000, RequestsPerMinute: 70000, TokensPerMinute: 70000000, Concurrent: 35000}, nil
	}
	type sample struct {
		Job  Job
		Time time.Duration
		Err  error
	}
	// Each lane may finish out of order. When early leases expire they can
	// return to the ready queue before the final batch is requested. Reserve
	// enough room to report a duplicate even if a full tail batch arrives.
	out := make(chan sample, ((n+batch-1)/batch)*batch)
	var group sync.WaitGroup
	start := time.Now()
	for lane := range 8 {
		group.Go(func() {
			for i := lane * batch; i < n; i += 8 * batch {
				at := time.Now()
				jobs, err := s.ClaimBatch(t.Context(), p.Scope, price, min(batch, n-i))
				dt := time.Since(at)
				if err != nil {
					out <- sample{Job{}, dt, err}
					continue
				}
				for _, job := range jobs {
					out <- sample{job, dt, err}
				}
			}
		})
	}
	group.Wait()
	close(out)
	wall := time.Since(start)
	latencies := []time.Duration{}
	ids := map[string]bool{}
	var claimed []Job
	for r := range out {
		if r.Err != nil || r.Job.Task.ID == "" || ids[r.Job.Task.ID] {
			t.Fatalf("admission failed or duplicate after %s · %d unique claims · task=%q · error=%v", wall, len(ids), r.Job.Task.ID, r.Err)
		}
		ids[r.Job.Task.ID] = true
		claimed = append(claimed, r.Job)
		latencies = append(latencies, r.Time)
	}
	if len(ids) != n {
		t.Fatal("missing assignments", len(ids))
	}
	slices.Sort(latencies)
	t.Logf("Real PostgreSQL admission against synthetic leases, 8 callers, batch=%d · %d unique claims in %v, %.1f/s · p50=%v p95=%v", batch, n, wall, float64(n)/wall.Seconds(), latencies[n/2], latencies[(n*95-1)/100])
	return claimed
}

func drillRenewals(t *testing.T, s *Store, p Principal, id string, jobs []Job) {
	t.Helper()
	const rounds = 4
	const lanes = 8
	batches := slices.Collect(slices.Chunk(jobs, MaxBatch))
	ids := make([]string, len(jobs))
	for i, j := range jobs {
		ids[i] = j.Task.ID
	}
	var times []time.Duration
	var elapsed time.Duration
	for range rounds {
		var floor time.Time
		mustWrite(t, s, p, func(tx *Tx) error { floor = tx.Now.Add(Lease); return nil })
		start := time.Now()
		latencies := make([]time.Duration, len(batches))
		var wg sync.WaitGroup
		for lane := range lanes {
			wg.Go(func() {
				for k := lane; k < len(batches); k += lanes {
					at := time.Now()
					if err := s.RenewBatch(t.Context(), batches[k]); err != nil {
						t.Error(err)
						return
					}
					latencies[k] = time.Since(at)
				}
			})
		}
		wg.Wait()
		duration := time.Since(start)
		elapsed += duration
		if len(jobs) == 35000 {
			t.Logf("Full synthetic heartbeat pass in %v. Heartbeat period %v, lease %v", duration, Lease/3, Lease)
		}
		times = append(times, latencies...)
		if t.Failed() {
			t.FailNow()
		}
		if err := s.View(t.Context(), p, func(tx *Tx) error {
			var refreshed int
			tx.read(`SELECT count(*) FROM ensemble.live_leases WHERE mission=$1 AND id=ANY($2) AND lease_end>=$3`, &refreshed, id, ids, floor)
			if refreshed != len(jobs) {
				return fmt.Errorf("renewed %d of %d", refreshed, len(jobs))
			}
			return tx.failure
		}); err != nil {
			t.Fatal(err)
		}
	}
	slices.Sort(times)
	t.Logf("Real PostgreSQL renewals against synthetic leases, %d callers, batch=%d · %d passes × %d leases in %v, %.1f/s · group p50=%v p95=%v", lanes, MaxBatch, rounds, len(jobs), elapsed, float64(rounds*len(jobs))/elapsed.Seconds(), times[len(times)/2], times[(len(times)*95-1)/100])
}

func assertDeepPaging(t *testing.T, s *Store, p Principal, id string) {
	t.Helper()
	mustWrite(t, s, p, func(tx *Tx) error {
		tx.exec("SET LOCAL plan_cache_mode=force_generic_plan")
		m, err := tx.Mission(id)
		if err != nil {
			return err
		}
		reads := func() int64 {
			var n int64
			tx.read(`SELECT sum(coalesce(idx_tup_fetch,0)+seq_tup_read)::bigint FROM pg_stat_xact_user_tables WHERE schemaname='ensemble' AND relname IN ('tasks','expenses','live_leases')`, &n)
			return n
		}
		for _, state := range []string{"", "running", "charges"} {
			n := 0
			prev := reads()
			if state == "charges" {
				v, err := tx.Expenses(m, "attempt_worker10090")
				if err != nil {
					return err
				}
				n = len(v.Items)
			} else {
				v, err := tx.Tasks(m, "worker9900", state)
				if err != nil {
					return err
				}
				n = len(v.Items)
			}
			cost := reads() - prev
			t.Logf("Deep mission page %q · %d items · %d rows", state, n, cost)
			if n != PageSize || cost > 800 {
				t.Errorf("unbounded mission history %s: %d items, %d rows", state, n, cost)
			}
		}
		return tx.failure
	})
}

func scaleMission(t *testing.T, s *Store, p Principal) string {
	t.Helper()
	id := makeMission(t, s, p, Micro, false)
	for _, band := range []int64{100, 1000, 5000, 10000, 25000, 35000} {
		runCommand(t, s, p, id, Control{Action: "scale", Proposed: band, OptIn: true, Text: "Synthetic resident drill"})
		for _, d := range inspect(t, s, p, id).Decisions {
			if d.State == "pending" {
				mustWrite(t, s, p, func(tx *Tx) error { _, err := tx.Respond(d.ID, Response{Accept: true, Digest: d.Digest}); return err })
			}
		}
	}
	return id
}

// Only the synthetic tree is inserted directly. For renewal and control
// exercises, leafState=ready takes every assignment through ClaimBatch.
func seedTree(t *testing.T, s *Store, p Principal, id, leafState string) {
	t.Helper()
	seedTreeWithReservation(t, s, p, id, leafState, 0)
}

func seedTreeWithReservation(t *testing.T, s *Store, p Principal, id, leafState string, unit int64) {
	t.Helper()
	mustWrite(t, s, p, func(tx *Tx) error {
		m, err := tx.Mission(id)
		if err != nil {
			return err
		}
		root := tx.tasks(id)[0]
		root.State = "waiting"
		tx.putTask(&root)
		for _, level := range []struct {
			prefix, parent         string
			depth, total, children int
		}{{"branch", root.ID, 2, 35, 35}, {"team", "branch", 3, 1400, 40}, {"worker", "team", 4, 35000, 25}} {
			role, state := "coordinator", "waiting"
			if level.depth == 4 {
				role, state = "analyst", leafState
			}
			body := Task{Mission: id, Revision: 1, Role: role, State: state, Depth: level.depth, Grant: grant(role, false), Provider: "local/drill", Epoch: 1, Created: tx.Now, ReadyAt: tx.Now, Until: tx.Now.Add(5 * time.Minute)}
			tx.exec(`INSERT INTO ensemble.tasks(tenant,space,id,mission,data)
       SELECT $1,$2,$3||i,$4,$5::jsonb||jsonb_build_object(
        'id',$3||i,'attempt','attempt_'||$3||i,'name','Synthetic '||i,
        'parent',CASE WHEN $6::int=2 THEN $7::text ELSE $7||((i-1)/$8::int+1) END)
       FROM generate_series(1,$9::int) i`, p.Tenant, p.Space, level.prefix, id, body, level.depth, level.parent, level.children, level.total)
		}
		if leafState == "ready" {
			return tx.failure
		}
		tx.exec(`INSERT INTO ensemble.expenses(tenant,space,id,mission,data)
       SELECT $1,$2,data->>'attempt',$3,$4::jsonb||jsonb_build_object(
        'id',data->>'attempt','attempt',data->>'attempt','task',id)
       FROM ensemble.tasks WHERE mission=$3 AND data->>'state'='running'`, p.Tenant, p.Space, id, Expense{Mission: id, State: "held", Provider: "local/drill", At: tx.Now, Account: "one-provider", Tokens: 1000, Reserved: unit})
		if tx.slots(m) {
			return errors.New("additional slot available at ceiling")
		}
		return tx.failure
	})
}

func checkRecallWave(t *testing.T, s *Store, p Principal, id string, jobs []Job) {
	t.Helper()
	started := time.Now()
	receipt := stopRecord(t, s, p, id, 0, "")
	if receipt.Assigned != 35000 || receipt.Returned != 0 || receipt.UnknownBills != 0 || receipt.Work.Next == "" || len(receipt.Work.Items) != PageSize {
		t.Fatal("wrong initial recall", receipt.Assigned, receipt.Returned, receipt.UnknownBills, len(receipt.Work.Items))
	}
	t.Logf("35,000 synthetic leases captured · transaction start to fence %v · first receipt page %v", receipt.FencedAt.Sub(receipt.StartedAt), time.Since(started))
	// Only the leases actually issued by ClaimBatch have a verifiable
	// executor. In the shorter run, all remaining returns must stay missing.
	const lanes = 8
	batches := slices.Collect(slices.Chunk(jobs, MaxBatch))
	started = time.Now()
	var wg sync.WaitGroup
	for i := range lanes {
		wg.Go(func() {
			for k := i; k < len(batches); k += lanes {
				if err := s.ReturnRecalled(t.Context(), batches[k]); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	wg.Wait()
	elapsed := time.Since(started)
	started = time.Now()
	after := stopRecord(t, s, p, id, receipt.Generation, receipt.Work.Next)
	if after.Assigned != 35000 || after.Returned != len(jobs) || after.UnknownBills != 0 || after.LastReturn == nil || after.FencedAt != receipt.FencedAt || len(after.Work.Items) != PageSize || after.Work.Next <= receipt.Work.Next {
		t.Fatal("wrong return count or sequence", after.Returned, after.Assigned, after.LastReturn)
	}
	t.Logf("%d synthetic returns, 8 callers · %v · recorded %v from transaction start · next page %v", after.Returned, elapsed, after.LastReturn.Sub(after.StartedAt), time.Since(started))
}
