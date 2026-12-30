package core

import (
	"errors"
	"os"
	"testing"
	"time"
)

// A few relevant messages must remain cheap to retrieve even if many
// thousands of later posts are human-only or bound for another provider.
func TestTopicBurst(t *testing.T) {
	if os.Getenv("ISA_SCALE_TEST") != "yes" {
		t.Skip("make scale")
	}
	s := database(t)
	p := seed(t, s)
	rollback := errors.New("end subscription load")
	err := s.Write(t.Context(), p, func(tx *Tx) error {
		tx.exec("SET LOCAL plan_cache_mode=force_generic_plan")
		for _, id := range []string{"team", "a", "b", "c", "d", "other"} {
			tx.save("threads", id, Thread{ID: id, Owner: p.User, Created: tx.Now})
		}
		tx.exec(`INSERT INTO isa.posts(tenant,space,id,data,accepted_at)
   SELECT $1,$2,'post_'||n,jsonb_build_object('id','post_'||n,
     'thread',CASE WHEN n<=8 THEN (ARRAY['a','b','c','d'])[1+(n%4)] WHEN n=9 OR n>28000 THEN 'team' WHEN n<=21000 THEN 'a' ELSE 'other' END,
     'held',false, 'allowAgents', n<=28000, 'route',CASE WHEN n<=9 OR n>21000 THEN '' ELSE 'anthropic' END,
     'author','alex','intent','finding','text','synthetic source','created',$3::timestamptz)
    ,$3::timestamptz+n*interval '1 microsecond'
   FROM generate_series(1,35000) n`, p.Tenant, p.Space, tx.Now)
		if tx.failure != nil {
			return tx.failure
		}
		reads := func() int64 {
			var n int64
			tx.read(`SELECT sum(coalesce(idx_tup_fetch,0)+seq_tup_read)::bigint FROM pg_stat_xact_user_tables WHERE schemaname='isa' AND relname IN ('posts','threads')`, &n)
			return n
		}
		for _, variant := range []string{"recent", "follow", "team only"} {
			m := Mission{ID: "demo", Topic: "team", Forum: true, Mode: Connected, Created: tx.Now, Providers: []string{"openai"}}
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
			got := tx.expose(&m, Task{Grant: Grant{Forum: true}})
			elapsed := time.Since(start)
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
				if !post.AllowAgents || post.Route != "" || variant == "follow" && post.Thread == "other" {
					t.Fatal("out of scope", variant, post)
				}
			}
			t.Logf("35,000 posts · %s · retrieved %d eligible messages from %d rows in %v", variant, n, cost, elapsed)
			if cost > 256 {
				t.Errorf("unbounded %s with a cold plan, read %d rows", variant, cost)
			}
			before = reads()
			again := tx.expose(&m, Task{Grant: Grant{Forum: true}})
			if len(again) != n || !tx.sourcesClear(m) {
				t.Fatal("repeat delivery lost source eligibility", variant, tx.failure)
			}
			for i, post := range again {
				if post.ID != got[i].ID {
					t.Fatal("unstable repeated selection", variant)
				}
			}
			repeatCost := reads() - before
			t.Logf("35,000 posts · %s · repeated selection with authorization read %d rows", variant, repeatCost)
			if repeatCost > 256 {
				t.Errorf("unbounded repeated %s, read %d rows", variant, repeatCost)
			}
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
}
