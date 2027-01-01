package core

import (
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// A sample consisting of a single popular source makes a repeated full
// scan look cheap when a long tail of unrelated leaves arrives immediately
// afterwards. Exercise both settings and ensure the caller's choice survives.
func TestImpactSkew(t *testing.T) {
	if os.Getenv("ENSEMBLE_SCALE_TEST") != "yes" {
		t.Skip("make scale")
	}
	s := database(t)
	p := seed(t, s)
	ctx := t.Context()
	admin, err := pgx.Connect(ctx, os.Getenv("ENSEMBLE_ADMIN_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)
	if !strings.HasPrefix(admin.Config().Database, "ensemble_drill_") {
		t.Fatal("requires the disposable scale database")
	}
	var root, thread string
	add := func(tx *Tx, first, last int) {
		tx.exec(`INSERT INTO ensemble.posts(tenant,space,id,data)
    SELECT $1,$2,'stat_'||i,$3::jsonb||jsonb_build_object(
      'id','stat_'||i,'references',jsonb_build_array(CASE WHEN i<=32 THEN $4::text ELSE 'stat_'||(i-32) END))
    FROM generate_series($5::int,$6::int) i`, p.Tenant, p.Space, Post{Thread: thread, Text: "Example", Intent: "result", Created: tx.Now}, root, first, last)
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		th, err := tx.CreateThread(NewThread{Title: "Sample"})
		if err != nil {
			return err
		}
		thread = th.ID
		root = citePost(t, tx, th.ID, "finding", "Source")
		add(tx, 1, 32)
		return tx.failure
	})
	id := impactAlert(t, s, p, root)
	if _, err := admin.Exec(ctx, "ANALYZE ensemble.post_links"); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		// New links are visible only inside this transaction. No automatic
		// statistics refresh can see them before we query the graph.
		add(tx, 33, 512)
		tx.exec("SET LOCAL plan_cache_mode=force_generic_plan")
		reads := func() int {
			var v int
			tx.read(`SELECT coalesce(idx_tup_fetch,0)+seq_tup_read FROM pg_stat_xact_user_tables WHERE schemaname='ensemble' AND relname='post_links'`, &v)
			return v
		}
		for _, setting := range []string{"on", "off", "on"} {
			tx.exec("SET LOCAL enable_seqscan=" + setting)
			pre := reads()
			g, err := tx.InspectImpact(id, "")
			if err != nil {
				return err
			}
			delta := reads() - pre
			var mode string
			tx.read("SHOW enable_seqscan", &mode)
			if mode != setting || g.Citations != 512 || g.Posts != 513 || g.Contexts != 0 || g.Releases != 0 || delta > 513*8 {
				t.Fatalf("mode %s became %s, %d links, %d reads", setting, mode, g.Citations, delta)
			}
			t.Logf("Single-source statistics · %d links · %d reads · original planner setting %s preserved", g.Citations, delta, mode)
		}
		return tx.failure
	})
	// Collect statistics without any of the following workspace's posts.
	// TestTopicBurst then inserts that workspace and queries in one transaction.
	if _, err := admin.Exec(ctx, "ANALYZE ensemble.posts; ANALYZE ensemble.threads"); err != nil {
		t.Fatal(err)
	}
	t.Run("DifferentWorkspace", TestTopicBurst)
	// Give the planner 10,043 equally small threads in the first
	// workspace. Their route is common. A workspace-wide route lookup
	// appears cheap until one thread grows in a fresh tenant.
	mustWrite(t, s, p, func(tx *Tx) error {
		tx.exec(`INSERT INTO ensemble.threads(tenant,space,id,data,accepted_at)
			SELECT $1,$2,'room_'||i,jsonb_build_object('id','room_'||i,'private',false),$3::timestamptz
			FROM generate_series(1,10043) i`, p.Tenant, p.Space, tx.Now)
		threadReads := func() int64 {
			var n int64
			tx.read(`SELECT (coalesce(idx_tup_fetch,0)+seq_tup_read)::bigint FROM pg_stat_xact_user_tables
				WHERE schemaname='ensemble' AND relname='threads'`, &n)
			return n
		}
		before := threadReads()
		tx.exec(`INSERT INTO ensemble.posts(tenant,space,id,data,accepted_at)
			SELECT $1,$2,'branch_'||i,(src.data-'references')||jsonb_build_object(
			'id','branch_'||i,'thread','room_'||i,'allowAgents',true,'held',false,'author','alex',
			'intent','finding','text','synthetic branch'),$3::timestamptz
			FROM ensemble.posts src CROSS JOIN generate_series(1,10043) i
			WHERE src.tenant=$1 AND src.space=$2 AND src.id='stat_1'`, p.Tenant, p.Space, tx.Now)
		if tx.failure != nil {
			return tx.failure
		}
		delta := threadReads() - before
		t.Logf("Updated 10,043 thread counters in %d row reads", delta)
		if delta > 4*10043 {
			t.Fatalf("unbounded thread updates: %d", delta)
		}
		var count int
		if !tx.read(`SELECT count(*) FROM ensemble.threads WHERE starts_with(id,'room_') AND post_count=1`, &count) || count != 10043 {
			t.Fatal("missing topic skew", count, tx.failure)
		}
		return tx.failure
	})
	if _, err := admin.Exec(ctx, "ANALYZE ensemble.posts"); err != nil {
		t.Fatal(err)
	}
	t.Run("ManySmallThreads", TestTopicBurst)
	// Exercise the first topic page before and after the planner learns
	// about the larger workspace. This probe uses a fresh tenant each time.
	t.Run("ColdTopicList", testNewWorkspaceTopic)
	if _, err := admin.Exec(ctx, "ANALYZE ensemble.threads"); err != nil {
		t.Fatal(err)
	}
	t.Run("WarmTopicList", testNewWorkspaceTopic)
}

func testNewWorkspaceTopic(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	mustWrite(t, s, p, func(tx *Tx) error {
		th, err := tx.CreateThread(NewThread{Title: "First discussion"})
		if err != nil {
			return err
		}
		citePost(t, tx, th.ID, "finding", "One reading")
		reads := func() int64 {
			var n int64
			tx.read(`SELECT sum(coalesce(idx_tup_fetch,0)+seq_tup_read)::bigint FROM pg_stat_xact_user_tables WHERE schemaname='ensemble' AND relname IN ('posts','threads')`, &n)
			return n
		}
		for _, mode := range []string{"force_generic_plan", "force_custom_plan"} {
			tx.exec("SET LOCAL plan_cache_mode=" + mode)
			tx.exec("SET LOCAL enable_seqscan=on")
			base := reads()
			page, err := tx.topicPage(ForumQuery{})
			if err != nil {
				return err
			}
			used := reads() - base
			t.Logf("%s · %d row reads for the new workspace", mode, used)
			if used <= 0 || used > 60 || len(page.Topics) != 1 || page.Topics[0].Thread.ID != th.ID || page.Topics[0].Count != 1 {
				t.Errorf("wrong or unbounded first topic page")
			}
			var restored string
			if !tx.read("SHOW enable_seqscan", &restored) || restored != "on" {
				t.Fatal("topic paging changed caller preferences")
			}
		}
		return tx.failure
	})
}
