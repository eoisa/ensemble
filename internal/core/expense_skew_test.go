package core

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// A large rollback leaves index pages behind. Analyze just one live
// receipt, then add a second customer's rows in the transaction being
// measured. Automatic statistics refreshes cannot see the new rows yet.
func TestExpenseSkew(t *testing.T) {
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
		t.Fatal("requires the disposable scale database")
	}
	p, q := seed(t, s), seed(t, s)
	id := makeMission(t, s, p, Micro, false)
	makeMission(t, s, q, Micro, false)
	take(t, s, q, 0)
	add := func(tx *Tx) error {
		tx.exec(`INSERT INTO ensemble.expenses(tenant,space,id,mission,data)
   SELECT $1,$2,'attempt_worker'||i,$3,$4::jsonb||jsonb_build_object(
    'id','attempt_worker'||i,'attempt','attempt_worker'||i,'task','worker'||i)
   FROM generate_series(1,35000) i`, p.Tenant, p.Space, id, Expense{Mission: id, State: "held", Provider: "local/drill", At: tx.Now, Account: "one-provider", Tokens: 1000})
		return tx.failure
	}
	rollback := errors.New("end expense skew drill")
	err = s.Write(ctx, p, func(tx *Tx) error {
		if err := add(tx); err != nil {
			return err
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	// The remaining scale tests will also see statistics for just
	// two tasks and one exposure before inserting the large workspace.
	if _, err = admin.Exec(ctx, "ANALYZE ensemble.expenses,ensemble.tasks,ensemble.exposures"); err != nil {
		t.Fatal(err)
	}
	err = s.Write(ctx, p, func(tx *Tx) error {
		if err := add(tx); err != nil {
			return err
		}
		tx.exec("SET LOCAL plan_cache_mode=force_generic_plan")
		m, err := tx.Mission(id)
		if err != nil {
			return err
		}
		reads := func() int64 {
			var n int64
			tx.read(`SELECT coalesce(idx_tup_fetch,0)+seq_tup_read FROM pg_stat_xact_user_tables WHERE schemaname='ensemble' AND relname='expenses'`, &n)
			return n
		}
		for _, setting := range []string{"on", "off", "on"} {
			tx.exec("SET LOCAL enable_sort=" + setting)
			for _, after := range []string{"", "attempt_worker10090"} {
				start := reads()
				page, err := tx.Expenses(m, after)
				if err != nil {
					return err
				}
				delta := reads() - start
				var mode string
				tx.read("SHOW enable_sort", &mode)
				t.Logf("Generic plan after rollback · sort %s · marker %q · %d receipt reads", mode, after, delta)
				if len(page.Items) != PageSize || page.Next == "" || page.Items[0].Account != "" || mode != setting || delta > 800 {
					t.Errorf("wrong or unbounded charge page: %d items, %d rows, mode %s", len(page.Items), delta, mode)
				}
			}
		}
		start := reads()
		tx.usage("other-provider")
		delta := reads() - start
		t.Log("Unrelated account lookup", delta)
		if delta > 800 {
			t.Errorf("unbounded account window %d", delta)
		}
		// The same non-null attempt cannot be charged under a second key.
		var duplicate string
		if tx.read(`INSERT INTO ensemble.expenses(tenant,space,id,mission,data)
    SELECT tenant,space,'second_charge',mission,data||'{"id":"second_charge"}'::jsonb
    FROM ensemble.expenses WHERE tenant=$1 AND space=$2 AND id='attempt_worker1'
    ON CONFLICT DO NOTHING RETURNING id`, &duplicate, p.Tenant, p.Space) {
			t.Fatal("duplicate billing attempt was accepted")
		}
		if tx.failure != nil {
			return tx.failure
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
}
