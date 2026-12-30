package core

import (
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/eoisa/isa-harness/internal/capacity"
)

// Read a full revision with cold statistics and a generic plan. Exercise
// old revisions, an orphan on each side and a mismatched mission as well
// as ordinary settlements. Count rows instead of asserting wall time.
func TestReceiptBurst(t *testing.T) {
	if os.Getenv("ISA_SCALE_TEST") != "yes" {
		t.Skip("make scale")
	}
	s := database(t)
	p := seed(t, s)
	rollback := errors.New("end expense recount drill")
	err := s.Write(t.Context(), p, func(tx *Tx) error {
		tx.exec("SET LOCAL plan_cache_mode=force_generic_plan")
		m := Mission{ID: "recount", Revision: 2, Created: tx.Now, Owner: p.User, State: "delivered"}
		tx.putMission(&m)
		alt := m
		alt.ID = "other"
		tx.putMission(&alt)
		// Build the fixture in the same bounded groups a worker store can
		// supply. A single insert of 35,000 observations also runs 140,000
		// foreign key checks in one statement. Keep the ordinary timeout,
		// the transaction, cold statistics and forced generic plans.
		fill := func(table string, end int, q string, body ...any) error {
			start := time.Now()
			for lo := 1; lo <= end; lo += MaxBatch {
				hi := min(end, lo+MaxBatch-1)
				tx.exec(q, append([]any{p.Tenant, p.Space, lo, hi}, body...)...)
				if tx.failure != nil {
					return fmt.Errorf("loading %s %d..%d: %w", table, lo, hi, tx.failure)
				}
			}
			var n int64
			tx.read(`SELECT sum(coalesce(idx_tup_fetch,0)+seq_tup_read)::bigint FROM pg_stat_xact_user_tables WHERE schemaname='isa'`, &n)
			t.Logf("loaded %s in %v · cumulative rows read %d", table, time.Since(start), n)
			if n > 350000 {
				return fmt.Errorf("excessive fixture reads after loading %s: %d", table, n)
			}
			return tx.failure
		}
		if err := fill("exposures", 35005, `INSERT INTO isa.exposures(tenant,space,id,data)
    SELECT $1,$2,'attempt_'||n,$5::jsonb||jsonb_build_object(
      'task','worker_'||n,'id','attempt_'||n,'attempt','attempt_'||n,
      'revision',CASE WHEN n=35001 THEN 1 ELSE 2 END,
      'mission',CASE WHEN n=35002 THEN 'other' ELSE 'recount' END)
    FROM generate_series($3::int,$4::int) n`, Exposure{At: tx.Now, Executor: "process", Provider: "local/drill"}); err != nil {
			return err
		}
		if err := fill("expenses", 35006, `INSERT INTO isa.expenses(tenant,space,id,mission,data)
    SELECT $1,$2,'attempt_'||n,'recount',$5::jsonb||jsonb_build_object(
      'task','worker_'||n,'id','attempt_'||n,'attempt','attempt_'||n,
      'state',CASE WHEN n=35003 THEN 'held' WHEN n=35004 THEN 'unknown' ELSE 'settled' END)
    FROM generate_series($3::int,$4::int) n WHERE n<>35005`, Expense{Mission: m.ID, Provider: "local/drill", At: tx.Now}); err != nil {
			return err
		}
		if err := fill("tasks", 35000, `INSERT INTO isa.tasks(tenant,space,id,mission,data)
    SELECT $1,$2,'worker_'||n,'recount',$5::jsonb||jsonb_build_object('id','worker_'||n,'attempt','attempt_'||n,'epoch',1)
    FROM generate_series($3::int,$4::int) n`, Task{Mission: m.ID, State: "accepted", Role: "analyst", Revision: 2, Created: tx.Now, ReadyAt: tx.Now}); err != nil {
			return err
		}
		if err := fill("observations", 35000, `INSERT INTO isa.observations(tenant,space,mission,revision,task,attempt,epoch,receipt,data)
    SELECT $1,$2,'recount',2,'worker_'||n,'attempt_'||n,1,'receipt_'||n,
      jsonb_build_object('worker','worker_'||n,'role','worker','generation',1,'grantedNs',1,'untilNs',2,'spans','[]'::jsonb)
    FROM generate_series($3::int,$4::int) n`); err != nil {
			return err
		}
		reads := func() int64 {
			var n int64
			tx.read(`SELECT sum(coalesce(idx_tup_fetch,0)+seq_tup_read)::bigint FROM pg_stat_xact_user_tables WHERE schemaname='isa' AND relname IN ('expenses','exposures','corpus_grades','observations','tasks')`, &n)
			return n
		}
		before := reads()
		started := time.Now()
		n := tx.settledAttempts(m)
		if tx.failure != nil {
			return tx.failure
		}
		cost := reads() - before
		t.Logf("35,000 receipts, cold recount · %d row reads in %v", cost, time.Since(started))
		if n != 35000 || cost > 150000 {
			t.Fatal("incorrect or unbounded recount", n, cost)
		}
		before = reads()
		started = time.Now()
		page, e := tx.Executors(m, "")
		if e != nil {
			return e
		}
		cost = reads() - before
		t.Logf("35,000 receipts, cold attribution · %d row reads in %v", cost, time.Since(started))
		if len(page.Items) != 1 || page.Items[0].Settled != 35000 || page.Items[0].Outstanding != 1 || page.Items[0].Unknown != 1 || page.Items[0].Recorded != 35000 || cost > 275000 {
			t.Fatal("incorrect or unbounded attribution", cost, page.Items)
		}
		w := capacity.Window{Owner: tx.measurementOwner(m)}
		for _, check := range []struct {
			label string
			read  func(Mission, capacity.Window, string, int, func(capacity.Assignment) error) error
		}{{"general", tx.eachAssignment}, {"evaluation", tx.evaluations}} {
			for _, limit := range []int{35000, 65} {
				before, started = reads(), time.Now()
				counted := 0
				err := check.read(m, w, "", limit, func(a capacity.Assignment) error {
					if len(a.Attempts) != 1 || a.ID != a.Attempts[0].Worker {
						return errors.New("wrong worker")
					}
					counted++
					return nil
				})
				if err != nil {
					return err
				}
				cost = reads() - before
				t.Logf("35,000 receipts, %s, %d assignments · %d row reads in %v", check.label, limit, cost, time.Since(started))
				if counted != limit || cost > int64(10*limit) {
					t.Fatal("unbounded activity page", cost, limit, counted)
				}
			}
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
}
