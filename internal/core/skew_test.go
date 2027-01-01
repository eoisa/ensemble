package core

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// A pgx connection can outlive a workspace transaction. Exercise a generic
// plan initially costed for the single-task customer, then reused for the
// 36,436-task customer. Test page visits rather than CPU or wall time.
func skewCheck(t *testing.T, big, small Principal, jobs []Job) {
	t.Helper()
	ctx := t.Context()
	admin, err := pgx.Connect(ctx, os.Getenv("ENSEMBLE_ADMIN_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)
	if !strings.HasPrefix(admin.Config().Database, "ensemble_drill_") {
		t.Fatal("skew check requires the disposable scale database")
	}
	if _, err = admin.Exec(ctx, "ANALYZE ensemble.tasks,ensemble.exposures,ensemble.expenses"); err != nil {
		t.Fatal(err)
	}
	db, err := pgx.Connect(ctx, os.Getenv("ENSEMBLE_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)
	if _, err = db.Exec(ctx, "SET plan_cache_mode=force_generic_plan"); err != nil {
		t.Fatal(err)
	}
	// The server formats the test values as quoted SQL literals. PREPARE /
	// EXPLAIN EXECUTE do not support bind variables in the EXECUTE arguments.
	var tasks, attempts []string
	for _, j := range jobs[:MaxBatch] {
		tasks = append(tasks, j.Task.ID)
		attempts = append(attempts, j.Task.Attempt)
	}
	var get, batch string
	if err = db.QueryRow(ctx, `SELECT
  format('EXECUTE test_id(%L,%L,%L)',$1::text,$2::text,$3::text),
  format('EXECUTE test_batch(%L,%L,%L,%L)',$4::text[],$5::text[],$2::text,$3::text)`,
		tasks[0], big.Tenant, big.Space, tasks, attempts).Scan(&get, &batch); err != nil {
		t.Fatal(err)
	}
	for _, principal := range []Principal{small, big} {
		err = pgx.BeginTxFunc(ctx, db, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, "SELECT set_config('ensemble.tenant',$1,true),set_config('ensemble.space',$2,true)", principal.Tenant, principal.Space); err != nil {
				return err
			}
			if principal == small {
				for _, q := range []string{"PREPARE test_id(text,text,text) AS " + lookup("tasks"), "PREPARE test_batch(text[],text[],text,text) AS " + leaseRows} {
					if _, err := tx.Exec(ctx, q); err != nil {
						return err
					}
				}
				// Even an explicit large-customer key is useless to this transaction.
				var obj Task
				if err := tx.QueryRow(ctx, get).Scan(&obj); !errors.Is(err, pgx.ErrNoRows) {
					return errors.New("wrong scope returned a task")
				}
				rows, err := tx.Query(ctx, batch)
				if err != nil {
					return err
				}
				defer rows.Close()
				n := 0
				for rows.Next() {
					var row leaseRow
					if err = rows.Scan(&row.task, &row.input, &row.expense); err != nil {
						return err
					}
					if row.task.ID != "" || row.input.ID != "" || row.expense.ID != "" {
						return errors.New("wrong scope returned a lease")
					}
					n++
				}
				if n != MaxBatch {
					return errors.New("missing probe rows")
				}
				return rows.Err()
			}
			rows, err := tx.Query(ctx, batch)
			if err != nil {
				return err
			}
			defer rows.Close()
			remaining := map[string]string{}
			for i, id := range tasks {
				remaining[id] = attempts[i]
			}
			for rows.Next() {
				var r leaseRow
				if err := rows.Scan(&r.task, &r.input, &r.expense); err != nil {
					return err
				}
				want, ok := remaining[r.task.ID]
				if !ok || want != r.task.Attempt || want != r.input.ID || want != r.expense.ID {
					return errors.New("incorrect receipt after changing workspace")
				}
				delete(remaining, r.task.ID)
			}
			if err := rows.Err(); err != nil {
				return err
			}
			if len(remaining) != 0 {
				return errors.New("incomplete receipts")
			}
			for _, probe := range []struct {
				name, sql    string
				rows, blocks int
			}{{"id", get, 1, 100}, {"lease batch", batch, MaxBatch, 2000}} {
				var result []struct {
					Plan struct {
						Rows  int `json:"Actual Rows"`
						Hits  int `json:"Shared Hit Blocks"`
						Reads int `json:"Shared Read Blocks"`
					} `json:"Plan"`
				}
				if err := tx.QueryRow(ctx, "EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) "+probe.sql).Scan(&result); err != nil {
					return err
				}
				if len(result) != 1 {
					return errors.New("missing query plan")
				}
				plan := result[0].Plan
				pages := plan.Hits + plan.Reads
				if plan.Rows != probe.rows || pages < 1 || pages > probe.blocks {
					return fmt.Errorf("%s unexpectedly returned %d rows with %d page visits", probe.name, plan.Rows, pages)
				}
				t.Logf("Generic plan after changing tenants · %s · %d rows · %d page visits", probe.name, plan.Rows, pages)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// Exercise the actual foreign-key checks used for a paid preflight on an
// un-analyzed burst, before the rest of the drill refreshes planner statistics.
// A normal EXPLAIN of the outer INSERT may hide trigger work. Read per-
// transaction counters inside an isolated rollback. Do not start any model.
func preflightReads(t *testing.T, big Principal, jobs []Job) {
	t.Helper()
	ctx := t.Context()
	db, err := pgx.Connect(ctx, os.Getenv("ENSEMBLE_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)
	if !strings.HasPrefix(db.Config().Database, "ensemble_drill_") {
		t.Fatal("preflight drill requires scratch database")
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "SELECT set_config('ensemble.tenant',$1,true),set_config('ensemble.space',$2,true),set_config('plan_cache_mode','force_generic_plan',true)", big.Tenant, big.Space); err != nil {
		t.Fatal(err)
	}
	var attempts []string
	for _, j := range jobs[:MaxBatch] {
		attempts = append(attempts, j.Task.Attempt)
	}
	testStartChecks(t, &Tx{ctx: ctx, db: tx, Scope: big.Scope, Now: time.Now()}, attempts)
}

// Use the same permission check and INSERT as an actual worker. A direct
// SQL insert here would bypass the statement-local preferences used for
// the two foreign keys. A repeat must fail before any provider sees it.
func testStartChecks(t *testing.T, tx *Tx, attempts []string) {
	t.Helper()
	if len(attempts) != MaxBatch {
		t.Fatal("expected a full dispatch batch")
	}
	rows := make([]leaseRow, MaxBatch)
	for i, key := range attempts {
		rows[i].expense = Expense{Attempt: key, Account: "one-provider"}
	}
	type reads struct{ index, seq int64 }
	stats := func(table string) reads {
		var n reads
		if err := tx.db.QueryRow(tx.ctx, `SELECT coalesce(idx_tup_fetch,0),seq_tup_read FROM pg_stat_xact_user_tables WHERE schemaname='ensemble' AND relname=$1`, table).Scan(&n.index, &n.seq); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := map[string]reads{"expenses": stats("expenses"), "exposures": stats("exposures")}
	for _, want := range []error{nil, ErrStale} {
		deferred, err := tx.startModels(Mission{Mode: Connected}, rows)
		if deferred || !errors.Is(err, want) {
			t.Fatalf("expected %v at preflight, deferred=%v error=%v", want, deferred, err)
		}
	}
	for _, table := range []string{"expenses", "exposures"} {
		got := stats(table)
		indexed := got.index - before[table].index
		seq := got.seq - before[table].seq
		t.Logf("Dispatch preflight · %d unique starts · %s index fetches %d, sequential reads %d", MaxBatch, table, indexed, seq)
		if indexed+seq < MaxBatch || indexed+seq > MaxBatch*8 {
			t.Errorf("missing or unbounded %s preflight", table)
		}
	}
	var actual int
	if !tx.read("SELECT count(*) FROM ensemble.model_starts WHERE tenant=$1 AND space=$2 AND attempt=ANY($3)", &actual, tx.Tenant, tx.Space, attempts) || actual != MaxBatch {
		t.Fatal("wrong number of recorded starts", actual, tx.failure)
	}
}
