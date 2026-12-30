package core

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// A control command must find the affected attempts even with a long
// settled history and another large mission in the same workspace.
// Keep new writes in the transaction so ANALYZE cannot see them.
func TestFencePaths(t *testing.T) {
	if os.Getenv("ISA_SCALE_TEST") != "yes" {
		t.Skip("make scale")
	}
	s := database(t)
	ctx := t.Context()
	admin, err := pgx.Connect(ctx, os.Getenv("ISA_ADMIN_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)
	if !strings.HasPrefix(admin.Config().Database, "isa_drill_") {
		t.Fatal("requires a disposable scale database")
	}
	p := seed(t, s)
	target := makeMission(t, s, p, Micro, false)
	j, err := s.Claim(ctx, p.Scope, func(Scope, Mission, Task) (Quote, error) { return Quote{Provider: "local/drill"}, nil })
	if err != nil || j.Mission.ID != target {
		t.Fatal("expected control task", err)
	}
	other := makeMission(t, s, p, Micro, false)
	if _, err = admin.Exec(ctx, "ANALYZE isa.tasks,isa.live_leases,isa.expenses"); err != nil {
		t.Fatal(err)
	}
	rollback := errors.New("end pause inspection")
	err = s.Write(ctx, p, func(tx *Tx) error {
		body := Task{Mission: other, Revision: 1, Role: "analyst", State: "running", Epoch: 1, Created: tx.Now, ReadyAt: tx.Now, Until: tx.Now.Add(Lease)}
		tx.exec(`INSERT INTO isa.tasks(tenant,space,id,mission,data)
 SELECT $1,$2,'job_'||i,$3,$4::jsonb||jsonb_build_object('id','job_'||i,'attempt','attempt_'||i)
 FROM generate_series(1,35000) i`, p.Tenant, p.Space, other, body)
		for _, state := range []string{"settled", "held"} {
			m, n := other, 35000
			if state == "settled" {
				m, n = target, 2400
			}
			tx.exec(`INSERT INTO isa.expenses(tenant,space,id,mission,data)
 SELECT $1,$2,$5||i,$3,$4::jsonb||jsonb_build_object('id',$5||i,'attempt',$5||i,'task','job_'||i)
 FROM generate_series(1,$6::int) i`, p.Tenant, p.Space, m, Expense{Mission: m, State: state, Provider: "local/drill", At: tx.Now, Account: "one-provider", Tokens: 1000}, state, n)
		}
		if tx.failure != nil {
			return tx.failure
		}
		reads := func() map[string]int64 {
			var rows map[string]int64
			tx.read(`SELECT jsonb_object_agg(relname,coalesce(idx_tup_fetch,0)+seq_tup_read)
 FROM pg_stat_xact_user_tables WHERE schemaname='isa'`, &rows)
			return rows
		}
		for _, mode := range []string{"force_custom_plan", "force_generic_plan"} {
			tx.exec("SAVEPOINT measurement")
			tx.exec("SET LOCAL plan_cache_mode=" + mode)
			before := reads()
			start := time.Now()
			if _, err := tx.CommandMission(target, Control{Action: "pause"}); err != nil {
				return err
			}
			after := reads()
			var count int64
			for table, n := range after {
				delta := n - before[table]
				if delta > 10 {
					t.Logf("%s · %s · %d reads", mode, table, delta)
				}
				count += delta
			}
			t.Logf("%s · pause one after 2,400 settled attempts beside 35,000 live jobs · %d reads · %v", mode, count, time.Since(start))
			if len(before) == 0 || len(after) == 0 || count <= 0 || count > 512 {
				t.Error("unbounded pause")
			}
			var x Task
			var charge Expense
			if !tx.get("tasks", j.Task.ID, &x) || x.State != "ready" || !tx.get("expenses", j.Task.Attempt, &charge) || charge.State != "settled" {
				t.Fatal("pause did not revoke the active attempt", x.State, charge.State, tx.failure)
			}
			var correct bool
			if !tx.read(`SELECT
        (SELECT count(*)=35000 FROM isa.expenses WHERE mission=$1 AND data->>'state'='held')
        AND (SELECT count(*)=35000 FROM isa.live_leases WHERE mission=$1)
        AND (SELECT count(*)=2401 FROM isa.expenses WHERE mission=$2 AND data->>'state'='settled')
        AND NOT EXISTS(SELECT 1 FROM isa.live_leases WHERE mission=$2)`, &correct, other, target) || !correct {
				t.Fatal("pause did not preserve the other mission", tx.failure)
			}
			tx.exec("ROLLBACK TO SAVEPOINT measurement")
			tx.exec("RELEASE SAVEPOINT measurement")
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
}
