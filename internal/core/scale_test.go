package core

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"
)

// This is a storage and control test. Rows represent synthetic resident
// workers. No model or tool work is performed and no active count is claimed.
func TestScaleFixture(t *testing.T) {
	if os.Getenv("ISA_SCALE_TEST") != "yes" {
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
	id := makeMission(t, s, p, Micro, false)
	for _, band := range []int64{100, 1000, 5000, 10000, 25000, 35000} {
		runCommand(t, s, p, id, Control{Action: "scale", Proposed: band, OptIn: true, Text: "Synthetic resident drill"})
		for _, d := range inspect(t, s, p, id).Decisions {
			if d.State == "pending" {
				mustWrite(t, s, p, func(tx *Tx) error { _, err := tx.Respond(d.ID, Response{Accept: true, Digest: d.Digest}); return err })
			}
		}
	}
	start := time.Now()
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
				role, state = "analyst", "running"
			}
			body := Task{Mission: id, Revision: 1, Role: role, State: state, Depth: level.depth, Grant: grant(role, false), Provider: "local/drill", Epoch: 1, Created: tx.Now, ReadyAt: tx.Now, Until: tx.Now.Add(time.Minute)}
			tx.exec(`INSERT INTO isa.tasks(tenant,space,id,mission,data)
       SELECT $1,$2,$3||i,$4,$5::jsonb||jsonb_build_object(
        'id',$3||i,'attempt','attempt_'||$3||i,'name','Synthetic '||i,
        'parent',CASE WHEN $6::int=2 THEN $7::text ELSE $7||((i-1)/$8::int+1) END)
       FROM generate_series(1,$9::int) i`, p.Tenant, p.Space, level.prefix, id, body, level.depth, level.parent, level.children, level.total)
		}
		tx.exec(`INSERT INTO isa.expenses(tenant,space,id,mission,data)
       SELECT $1,$2,data->>'attempt',$3,$4::jsonb||jsonb_build_object(
        'id',data->>'attempt','attempt',data->>'attempt','task',id)
       FROM isa.tasks WHERE mission=$3 AND data->>'state'='running'`, p.Tenant, p.Space, id, Expense{Mission: id, State: "held", Provider: "local/drill", At: tx.Now})
		if tx.slots(m) {
			return errors.New("additional slot available at ceiling")
		}
		return tx.failure
	})
	seedTime := time.Since(start)
	if admission(t, s, p, 0) {
		t.Fatal("capacity overflow")
	}
	verify := func(expect int) {
		t.Helper()
		if err := s.View(t.Context(), p, func(tx *Tx) error {
			var workers, leases, total int
			tx.read("SELECT count(*) FROM isa.tasks WHERE mission=$1 AND data->>'state'='running'", &workers, id)
			tx.read("SELECT count(*) FROM isa.expenses WHERE mission=$1 AND data->>'state'='held'", &leases, id)
			tx.read("SELECT count(*) FROM isa.tasks WHERE mission=$1", &total, id)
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
	// Exercise the secondary stop while the first tenant's reservations are full.
	start = time.Now()
	runCommand(t, s, q, control, Control{Action: "pause"})
	smallPause := time.Since(start)
	if err := s.Renew(t.Context(), small); !errors.Is(err, ErrStale) {
		t.Fatal("secondary pause failed", err)
	}
	verify(35000)
	type outcome struct {
		Elapsed time.Duration
		Err     error
	}
	finished := make(chan outcome, 1)
	launched := make(chan struct{})
	go func() {
		begin := time.Now()
		err := s.Write(t.Context(), p, func(tx *Tx) error {
			close(launched)
			_, err := tx.Safety(SafetyChange{Action: "freeze", Reason: "End of drill"})
			return err
		})
		finished <- outcome{time.Since(begin), err}
	}()
	select {
	case <-launched:
	case result := <-finished:
		t.Fatal("freeze failed to start", result.Err)
	case <-time.After(5 * time.Second):
		t.Fatal("control lock unavailable")
	}
	parallel := observe()
	result := <-finished
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	verify(0)
	if admission(t, s, p, 0) {
		t.Fatal("post-stop admission")
	}
	t.Logf("SYNTHETIC PostgreSQL drill · 35,000 resident leases / 1,436 coordinators / 0 model calls")
	t.Logf("seed=%v first_tenant_freeze=%v second_tenant_pause=%v", seedTime, result.Elapsed, smallPause)
	t.Logf("second_tenant_reads=%d per cohort, isolated_p95=%v concurrent_p95=%v ratio=%.3f", samples, baseline, parallel, float64(parallel)/float64(baseline))
}
