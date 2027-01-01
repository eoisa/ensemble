package core

import (
	"errors"
	"os"
	"testing"
	"time"
)

// A few relevant messages must remain cheap to retrieve even if many
// thousands of later posts are human-only or bound for another provider
// or product. The second 35,000 posts target the same discussions and
// routes but are all pinned to another snapshot.
func TestTopicBurst(t *testing.T) {
	if os.Getenv("ENSEMBLE_SCALE_TEST") != "yes" {
		t.Skip("make scale")
	}
	s := database(t)
	p := seed(t, s)
	rollback := errors.New("end subscription load")
	err := s.Write(t.Context(), p, func(tx *Tx) error {
		if err := seedTopicBurst(tx, p); err != nil {
			return err
		}
		if err := checkTopicBurst(t, tx); err != nil {
			return err
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
}
func seedTopicBurst(tx *Tx, p Principal) error {
	tx.exec("SET LOCAL plan_cache_mode=force_generic_plan")
	for _, id := range []string{"team", "a", "b", "c", "d", "other"} {
		tx.save("threads", id, Thread{ID: id, Owner: p.User, Created: tx.Now})
	}
	tx.exec(`INSERT INTO ensemble.posts(tenant,space,id,data,accepted_at)
   SELECT $1,$2,'post_'||n,jsonb_build_object('id','post_'||n,
     'thread',CASE WHEN n<=8 THEN (ARRAY['a','b','c','d'])[1+(n%4)] WHEN n=9 OR n>28000 THEN 'team' WHEN n<=21000 THEN 'a' ELSE 'other' END,
     'held',false, 'allowAgents', n<=28000, 'route',CASE WHEN n<=9 OR n>21000 THEN '' ELSE 'anthropic' END,
     'author','alex','intent','finding','text','synthetic source','created',$3::timestamptz)
    ||CASE WHEN n%2=1 THEN '{"agentSnapshot":"src_right"}'::jsonb ELSE '{}'::jsonb END
    ,$3::timestamptz+n*interval '1 microsecond'
   FROM generate_series(1,35000) n`, p.Tenant, p.Space, tx.Now)
	if tx.failure != nil {
		return tx.failure
	}
	for first := 1; first <= 35000; first += 5000 {
		tx.exec(`INSERT INTO ensemble.posts(tenant,space,id,data,accepted_at)
  SELECT $1,$2,'decoy_'||n,jsonb_build_object('id','decoy_'||n,
     'thread',(ARRAY['team','a','b','c','d'])[1+(n%5)],'agentSnapshot','src_other',
     'held',false, 'allowAgents',true, 'author','alex','intent','finding',
     'text','unrelated source','created',$3::timestamptz)
    ,$3::timestamptz+(35000+n)*interval '1 microsecond'
  FROM generate_series($4::int,$4::int+4999) n`, p.Tenant, p.Space, tx.Now, first)
		if tx.failure != nil {
			return tx.failure
		}
	}
	return tx.failure
}
func checkTopicBurst(t *testing.T, tx *Tx) error {
	t.Helper()
	reads := func() int64 {
		var n int64
		tx.read(`SELECT sum(coalesce(idx_tup_fetch,0)+seq_tup_read)::bigint FROM pg_stat_xact_user_tables WHERE schemaname='ensemble' AND relname IN ('posts','threads','objections')`, &n)
		return n
	}
	planner := func() string {
		var flags string
		tx.read(`SELECT concat_ws('/',current_setting('plan_cache_mode'),current_setting('enable_seqscan'),current_setting('enable_bitmapscan'),current_setting('enable_sort'),current_setting('jit'))`, &flags)
		return flags
	}
	for _, strategy := range []string{"force_generic_plan", "force_custom_plan"} {
		tx.exec("SET LOCAL plan_cache_mode=" + strategy)
		initial := planner()
		for _, variant := range []string{"recent", "follow", "team only"} {
			m := Mission{ID: "demo", Snapshot: "src_right", Topic: "team", Forum: true, Mode: Connected, Created: tx.Now, Providers: []string{"openai"}}
			n := 6
			if variant == "follow" {
				m.Follow = []string{"a", "b", "c", "d"}
				n = 9
			}
			if variant == "team only" {
				m.TeamOnly = true
				n = 1
			}
			before := reads()
			start := time.Now()
			got, _, _ := tx.expose(&m, Task{Grant: Grant{Forum: true}})
			elapsed := time.Since(start)
			if flags := planner(); flags != initial {
				t.Fatalf("feed changed planner from %s to %s", initial, flags)
			}
			cost := reads() - before
			if tx.failure != nil {
				return tx.failure
			}
			if variant == "recent" {
				n++
			} // the team thread is independent of the seed
			if len(got) != n {
				t.Fatal(variant, len(got), got)
			}
			for _, post := range got {
				if !post.permitsSnapshot(m.Snapshot) || !post.AllowAgents || post.Route != "" || variant == "follow" && post.Thread == "other" {
					t.Fatal("out of scope", variant, post)
				}
			}
			t.Logf("70,000 posts · %s · %s · retrieved %d eligible messages from %d rows in %v", strategy, variant, n, cost, elapsed)
			if cost > 256 {
				t.Errorf("unbounded %s with a cold plan, read %d rows", variant, cost)
			}
			before = reads()
			again, _, _ := tx.expose(&m, Task{Grant: Grant{Forum: true}})
			if len(again) != n || !tx.sourcesClear(m) {
				t.Fatal("repeat delivery lost source eligibility", variant, tx.failure)
			}
			for i, post := range again {
				if post.ID != got[i].ID {
					t.Fatal("unstable repeated selection", variant)
				}
			}
			if flags := planner(); flags != initial {
				t.Fatalf("repeat changed planner from %s to %s", initial, flags)
			}
			repeatCost := reads() - before
			t.Logf("70,000 posts · %s · %s · repeated selection with authorization read %d rows", strategy, variant, repeatCost)
			if repeatCost > 256 {
				t.Errorf("unbounded repeated %s, read %d rows", variant, repeatCost)
			}
		}
	}
	return tx.failure
}

// A dedicated task login must stay selective after the additional
// database checks. Run the same row limits with a large restricted
// discussion on a fresh three-role binding.
func TestLoginTopics(t *testing.T) {
	d, api, tasks, _ := splitForumPools(t)
	p := Principal{d.Scope, "admin"}
	const private = "restricted"
	mustWrite(t, api, p, func(tx *Tx) error {
		if err := seedTopicBurst(tx, p); err != nil {
			return err
		}
		tx.save("threads", private, Thread{ID: private, Private: true, Owner: p.User, Members: []string{p.User}, Created: tx.Now})
		tx.exec(`INSERT INTO ensemble.posts(tenant,space,id,data,accepted_at)
     SELECT $1,$2,'reserved_'||n,jsonb_build_object('id','reserved_'||n,'thread',$3::text,
       'held',false,'allowAgents',false,'author','admin','intent','finding','text','withheld','created',$4::timestamptz)
      ,$4::timestamptz+(70000+n)*interval '1 microsecond'
     FROM generate_series(1,35000) n`, p.Tenant, p.Space, private, tx.Now)
		var count int
		if !tx.read("SELECT count(*) FROM ensemble.posts WHERE topic_id=$1", &count, private) || count != 35000 {
			t.Fatal("missing private rows", count, tx.failure)
		}
		return tx.failure
	})
	err := tasks.system(t.Context(), p.Scope, func(tx *Tx) error {
		if err := checkTopicBurst(t, tx); err != nil {
			return err
		}
		var count int
		if !tx.read("SELECT count(*) FROM ensemble.posts WHERE topic_id=$1", &count, private) || count != 0 {
			t.Fatal("read restricted rows", count, tx.failure)
		}
		return tx.failure
	})
	if err != nil {
		t.Fatal(err)
	}
}
