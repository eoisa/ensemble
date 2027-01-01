package core

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// A freshly started large run can have planner statistics for only a
// single lease in a different workspace. Check both row retrieval and
// renewal before auto-analyze can see the synthetic assignments.
func TestLeasePaths(t *testing.T) {
	if os.Getenv("ENSEMBLE_SCALE_TEST") != "yes" {
		t.Skip("make scale")
	}
	s := database(t)
	ctx := t.Context()
	admin, err := pgx.Connect(ctx, os.Getenv("ENSEMBLE_ADMIN_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)
	if !strings.HasPrefix(admin.Config().Database, "ensemble_drill_") {
		t.Fatal("requires a disposable scale database")
	}
	p, q := seed(t, s), seed(t, s)
	id := makeMission(t, s, p, Micro, false)
	makeMission(t, s, q, Micro, false)
	take(t, s, q, 0)
	if _, err = admin.Exec(ctx, "ANALYZE ensemble.tasks,ensemble.live_leases"); err != nil {
		t.Fatal(err)
	}
	end := errors.New("end lease lookup drill")
	err = s.Write(ctx, p, func(tx *Tx) error {
		body := Task{Mission: id, Revision: 1, Role: "analyst", State: "running", Epoch: 1, Created: tx.Now, ReadyAt: tx.Now, Until: tx.Now.Add(Lease)}
		tx.exec(`INSERT INTO ensemble.tasks(tenant,space,id,mission,data)
    SELECT $1,$2,'job_'||i,$3,$4::jsonb||jsonb_build_object('id','job_'||i,'attempt','attempt_'||i)
    FROM generate_series(1,35000) i`, p.Tenant, p.Space, id, body)
		if tx.failure != nil {
			return tx.failure
		}
		reads := func() int64 {
			var n int64
			tx.read(`SELECT coalesce(idx_tup_fetch,0)+seq_tup_read FROM pg_stat_xact_user_tables WHERE schemaname='ensemble' AND relname='live_leases'`, &n)
			return n
		}
		var ids, attempts []string
		for i := range MaxBatch {
			n := strconv.Itoa(1 + 987*i)
			ids = append(ids, "job_"+n)
			attempts = append(attempts, "attempt_"+n)
		}
		for _, mode := range []string{"force_custom_plan", "force_generic_plan"} {
			tx.exec("SET LOCAL plan_cache_mode=" + mode)
			var before, after int64
			before = reads()
			rows, err := tx.db.Query(ctx, leaseRows, ids, attempts, p.Tenant, p.Space)
			if err != nil {
				return err
			}
			var tasks []Task
			for rows.Next() {
				var row leaseRow
				if err = rows.Scan(&row.task, &row.input, &row.expense); err != nil {
					rows.Close()
					return err
				}
				tasks = append(tasks, row.task)
			}
			if err = rows.Err(); err != nil {
				return err
			}
			if len(tasks) != MaxBatch || tasks[0].ID != ids[0] {
				t.Fatal("missing tasks", len(tasks))
			}
			after = reads()
			t.Logf("%s · %d task clocks via %d reads", mode, len(tasks), after-before)
			if after-before > 512 {
				t.Error("unbounded lease retrieval")
			}
			before = after
			if err = tx.extendLeases(tasks); err != nil {
				return err
			}
			after = reads()
			t.Logf("%s · %d heartbeat updates via %d reads", mode, len(tasks), after-before)
			if after-before > 512 {
				t.Error("unbounded lease extension")
			}
			before = after
			expired := list[Task](tx, "SELECT * FROM ensemble.expired_tasks($1,$2,$3,$4)", p.Tenant, p.Space, id, tx.Now.Add(time.Minute))
			after = reads()
			t.Logf("%s · %d expirations via %d reads", mode, len(expired), after-before)
			if len(expired) != 8 || after-before > 512 {
				t.Error("unbounded lease expiry")
			}
		}
		return end
	})
	if !errors.Is(err, end) {
		t.Fatal(err)
	}
}
