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

// A control command must find the affected attempts even with a long
// settled history and another large mission in the same workspace.
// Keep new writes in the transaction so ANALYZE cannot see them.
func TestFencePaths(t *testing.T) {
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
	p := seed(t, s)
	target := makeMission(t, s, p, Micro, false)
	j, err := s.Claim(ctx, p.Scope, func(Scope, Mission, Task) (Quote, error) { return Quote{Provider: "local/drill"}, nil })
	if err != nil || j.Mission.ID != target {
		t.Fatal("expected control task", err)
	}
	other := makeMission(t, s, p, Micro, false)
	if _, err = admin.Exec(ctx, "ANALYZE ensemble.tasks,ensemble.live_leases,ensemble.expenses,ensemble.exposures"); err != nil {
		t.Fatal(err)
	}
	rollback := errors.New("end pause inspection")
	err = s.Write(ctx, p, func(tx *Tx) error {
		body := Task{Mission: other, Revision: 1, Role: "analyst", State: "running", Epoch: 1, Created: tx.Now, ReadyAt: tx.Now, Until: tx.Now.Add(Lease)}
		tx.exec(`INSERT INTO ensemble.tasks(tenant,space,id,mission,data)
 SELECT $1,$2,'job_'||i,$3,$4::jsonb||jsonb_build_object('id','job_'||i,'attempt','held'||i)
 FROM generate_series(1,35000) i`, p.Tenant, p.Space, other, body)
		// Past workers on the target mission should not make one live
		// worker expensive to recall, even with a generic statement.
		tx.exec(`INSERT INTO ensemble.tasks(tenant,space,id,mission,data)
 SELECT $1,$2,'prior_'||i,$3,$4::jsonb||jsonb_build_object('id','prior_'||i,'attempt','old_'||i)
 FROM generate_series(1,2400) i`, p.Tenant, p.Space, target, Task{Mission: target, Revision: 1, Role: "analyst", State: "accepted", Epoch: 1, Created: tx.Now, ReadyAt: tx.Now})
		for _, state := range []string{"settled", "held"} {
			m, n := other, 35000
			if state == "settled" {
				m, n = target, 2400
			}
			tx.exec(`INSERT INTO ensemble.expenses(tenant,space,id,mission,data)
 SELECT $1,$2,$5||i,$3,$4::jsonb||jsonb_build_object('id',$5||i,'attempt',$5||i,'task','job_'||i)
 FROM generate_series(1,$6::int) i`, p.Tenant, p.Space, m, Expense{Mission: m, State: state, Provider: "local/drill", At: tx.Now, Account: "one-provider", Tokens: 1000}, state, n)
		}
		tx.exec(`INSERT INTO ensemble.exposures(tenant,space,id,data)
 SELECT $1,$2,'held'||i,$3::jsonb||jsonb_build_object(
   'id','held'||i,'attempt','held'||i,'task','job_'||i)
 FROM generate_series(1,35000) i`, p.Tenant, p.Space, Exposure{Mission: other, Revision: 1, Provider: "local/drill", At: tx.Now})
		var attempts []string
		for i := range MaxBatch {
			attempts = append(attempts, fmt.Sprintf("held%d", 35000-i))
		}
		if tx.failure != nil {
			return tx.failure
		}
		reads := func() map[string]int64 {
			var rows map[string]int64
			tx.read(`SELECT jsonb_object_agg(relname,coalesce(idx_tup_fetch,0)+seq_tup_read)
 FROM pg_stat_xact_user_tables WHERE schemaname='ensemble'`, &rows)
			return rows
		}
		// Exercise a caller that permits incremental sorting. A cached or
		// custom plan inside fence_work must leave that preference intact.
		tx.exec("SET LOCAL enable_incremental_sort=on")
		tx.exec("SET LOCAL enable_material=on")
		var bounded bool
		if !tx.read(`SELECT proconfig @> ARRAY['enable_incremental_sort=off','enable_material=off'] FROM pg_proc
           WHERE oid='ensemble.fence_work(text,text,text,integer,boolean)'::regprocedure`, &bounded) || !bounded {
			return errors.New("stop must avoid incremental sort and repeated materialization")
		}
		for _, mode := range []string{"force_custom_plan", "force_generic_plan"} {
			for _, action := range []string{"pause", "stop"} {
				for _, live := range []int{1, 32, 33, 65} {
					tx.exec("SAVEPOINT measurement")
					// Include unknown paid calls as well as the first free local call.
					if live > 1 {
						tx.exec(`INSERT INTO ensemble.tasks(tenant,space,id,mission,data)
 SELECT $1,$2,'extra_'||i,$3,$4::jsonb||jsonb_build_object('id','extra_'||i,'attempt','paid_'||i)
 FROM generate_series(1,$5::int) i`, p.Tenant, p.Space, target, Task{Mission: target, Revision: 1, Role: "analyst", State: "running", Epoch: 1, Created: tx.Now, ReadyAt: tx.Now, Until: tx.Now.Add(Lease)}, live-1)
						tx.exec(`INSERT INTO ensemble.expenses(tenant,space,id,mission,data)
 SELECT $1,$2,'paid_'||i,$3,$4::jsonb||jsonb_build_object('id','paid_'||i,'attempt','paid_'||i,'task','extra_'||i)
 FROM generate_series(1,$5::int) i`, p.Tenant, p.Space, target, Expense{Mission: target, Provider: "metered/drill", State: "held", At: tx.Now, Account: "two-provider", Reserved: 1}, live-1)
					}
					// A pause must leave the entire pending queue available for a
					// restart. A stop instead cancels the queued work, too.
					queued, want := 2400, "ready"
					if action == "stop" {
						queued, want = 1, "cancelled"
					}
					tx.exec(`INSERT INTO ensemble.tasks(tenant,space,id,mission,data)
 SELECT $1,$2,'queued_'||i,$3,$4::jsonb||jsonb_build_object('id','queued_'||i)
 FROM generate_series(1,$5::int) i`, p.Tenant, p.Space, target, Task{Mission: target, Revision: 1, Role: "analyst", State: "ready", Created: tx.Now, ReadyAt: tx.Now}, queued)
					tx.exec("SET LOCAL plan_cache_mode=" + mode)
					before := reads()
					start := time.Now()
					if _, err := tx.CommandMission(target, Control{Action: action}); err != nil {
						return err
					}
					after := reads()
					var setting string
					if !tx.read("SHOW enable_incremental_sort", &setting) || setting != "on" ||
						!tx.read("SHOW enable_material", &setting) || setting != "on" {
						return errors.New("fence_work changed caller preferences")
					}
					var count int64
					for table, n := range after {
						delta := n - before[table]
						if delta > 10 {
							t.Logf("%s · %s · %d reads", mode, table, delta)
						}
						count += delta
					}
					t.Logf("%s · %s %d after 2,400 settled attempts with %d queued beside 35,000 live jobs · %d reads · %v", mode, action, live, queued, count, time.Since(start))
					if len(before) == 0 || len(after) == 0 || count <= 0 || count > 512 {
						t.Error("unbounded", action)
					}
					var x Task
					var charge Expense
					if !tx.get("tasks", j.Task.ID, &x) || x.State != want || !tx.get("expenses", j.Task.Attempt, &charge) || charge.State != "settled" {
						t.Fatal(action, "did not revoke the active attempt", x.State, charge.State, tx.failure)
					}
					var correct bool
					if !tx.read(`SELECT
        (SELECT count(*)=35000 FROM ensemble.expenses WHERE mission=$1 AND data->>'state'='held')
        AND (SELECT count(*)=35000 FROM ensemble.live_leases WHERE mission=$1)
        AND (SELECT count(*)=$3 FROM ensemble.tasks WHERE mission=$2 AND worker_state=$4)
        AND (SELECT count(*)=2400 FROM ensemble.tasks WHERE mission=$2 AND worker_state='accepted')
        AND (SELECT count(*)=$5 FROM ensemble.expenses WHERE mission=$2 AND data->>'state'='unknown' AND (data->>'reserved')::bigint=1)
        AND NOT EXISTS(SELECT 1 FROM ensemble.expenses WHERE mission=$2 AND data->>'state'='held')
        AND (SELECT count(*)=2401 FROM ensemble.expenses WHERE mission=$2 AND data->>'state'='settled')
        AND NOT EXISTS(SELECT 1 FROM ensemble.live_leases WHERE mission=$2)`, &correct, other, target, queued+live, want, live-1) || !correct {
						t.Fatal(action, "did not preserve settled and unrelated work", tx.failure)
					}
					if live == 1 {
						testStartChecks(t, tx, attempts)
					}
					tx.exec("ROLLBACK TO SAVEPOINT measurement")
					tx.exec("RELEASE SAVEPOINT measurement")
				}
			}
		}
		// Still in the same transaction. The database has statistics on
		// two initial assignments and cannot have sampled the next 35,000.
		// A repeated scan of the selected set can exceed the production
		// statement deadline even if few heap rows are fetched.
		tx.exec("SET LOCAL plan_cache_mode=force_generic_plan")
		before := reads()
		start := time.Now()
		if _, err := tx.CommandMission(other, Control{Action: "pause"}); err != nil {
			return err
		}
		after := reads()
		var visits int64
		for table, n := range after {
			visits += n - before[table]
		}
		t.Logf("Pause 35,000 at once with cold statistics · %d row reads · %v", visits, time.Since(start))
		if visits < 35000 || visits > 12*35000 {
			t.Error("unbounded full pause")
		}
		var matched bool
		if !tx.read(`SELECT
        (SELECT count(*)=35000 FROM ensemble.expenses WHERE mission=$1 AND data->>'state'='settled')
        AND (SELECT count(*)=35000 FROM ensemble.tasks WHERE mission=$1 AND worker_state='ready' AND starts_with(id,'job_'))
        AND (SELECT count(*)=1 FROM ensemble.live_leases WHERE mission=$2)
        AND NOT EXISTS(SELECT 1 FROM ensemble.live_leases WHERE mission=$1)
        AND (SELECT assigned=35000 FROM ensemble.recalls WHERE mission=$1 AND generation=2)`, &matched, other, target) || !matched {
			t.Fatal("incomplete or misdirected bulk pause", tx.failure)
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
}
