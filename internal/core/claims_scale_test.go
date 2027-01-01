package core

import (
	"errors"
	"os"
	"testing"
	"time"
)

// A rare old objection remains reachable after a large burst of replies.
// Count real heap visits, including both indexed and sequential fetches.
func TestChallengeBurst(t *testing.T) {
	if os.Getenv("ENSEMBLE_SCALE_TEST") != "yes" {
		t.Skip("make scale")
	}
	s := database(t)
	p := seed(t, s)
	rollback := errors.New("end challenge drill")
	err := s.Write(t.Context(), p, func(tx *Tx) error {
		tx.exec("SET LOCAL plan_cache_mode=force_generic_plan")
		th, err := tx.CreateThread(NewThread{Title: "Sample rates"})
		if err != nil {
			return err
		}
		root := citePost(t, tx, th.ID, "finding", "Observed rates")
		// Keep each fixture statement within normal timeouts on a busy host.
		// Build the whole graph in this transaction before measuring the reads.
		const batch = 5000
		for start := 1; start <= 35000; start += batch {
			tx.exec(`INSERT INTO ensemble.posts(tenant,space,id,data,accepted_at)
     SELECT $1,$2,'q_'||n,jsonb_build_object('id','q_'||n,'thread',$3::text,'held',false,
      'author','sam','intent','challenge','text','Synthetic objection','references',jsonb_build_array($4::text),
      'created',$5::timestamptz),$5::timestamptz+n*interval '1 microsecond'
     FROM generate_series($6::int,$7::int) n`, tx.Tenant, tx.Space, th.ID, root, tx.Now, start, start+batch-1)
		}
		for start := 1; start <= 35000; start += batch {
			tx.exec(`INSERT INTO ensemble.posts(tenant,space,id,data)
     SELECT $1,$2,'a_'||n,jsonb_build_object('id','a_'||n,'thread',$3::text,'held',false,
      'author','alex','intent','result','text','Synthetic response','references',jsonb_build_array($4::text,'q_'||n),
      'created',$5::timestamptz)
     FROM generate_series($6::int,$7::int) n`, tx.Tenant, tx.Space, th.ID, root, tx.Now, max(start, 2), start+batch-1)
		}
		tx.exec(`UPDATE ensemble.objections SET answer='a_'||substr(objection,3),disposition='addressed'
       WHERE tenant=$1 AND space=$2 AND claim=$3 AND objection<>'q_1'`, tx.Tenant, tx.Space, root)
		if tx.failure != nil {
			return tx.failure
		}
		reads := func() int64 {
			var n int64
			tx.read(`SELECT sum(coalesce(idx_tup_fetch,0)+seq_tup_read)::bigint FROM pg_stat_xact_user_tables WHERE schemaname='ensemble' AND relname IN ('posts','objections','threads')`, &n)
			return n
		}
		var thRow Thread
		if !tx.get("threads", th.ID, &thRow) {
			return ErrMissing
		}
		prev := reads()
		page, _, err := tx.postPage(thRow, ForumQuery{Before: "q_40"})
		if err != nil {
			return err
		}
		if len(page.Posts) != PostLimit {
			t.Fatal("missing post records", len(page.Posts))
		}
		cost := reads() - prev
		t.Log("Deep post page rows", cost)
		if cost > 600 {
			t.Errorf("scanned unrelated posts: %d", cost)
		}
		prev = reads()
		topics, err := tx.topicPage(ForumQuery{})
		if err != nil {
			return err
		}
		if len(topics.Topics) != 1 || topics.Topics[0].Count != 70000 {
			t.Fatal("incorrect topic count", topics)
		}
		cost = reads() - prev
		t.Log("Topic count row reads", cost)
		if cost > 60 {
			t.Errorf("recounted a long discussion: %d", cost)
		}
		for _, q := range []ClaimQuery{{Post: root}, {Post: root, Before: "q_14"}, {Post: root, OpenOnly: true}} {
			prev := reads()
			start := time.Now()
			h, err := tx.Claim(q)
			took := time.Since(start)
			cost := reads() - prev
			if err != nil {
				return err
			}
			t.Logf("35,000 challenges · open only %t · before %q · %d replies · %d rows · %s", q.OpenOnly, q.Before, len(h.Objections), cost, took)
			if h.Post.Challenges != "open" || !h.Limited || q.OpenOnly && (len(h.Objections) != 1 || h.Objections[0].Challenge.ID != "q_1") || !q.OpenOnly && len(h.Objections) != objectionPageSize {
				t.Fatal("incorrect challenge page")
			}
			if cost > 600 {
				t.Errorf("scanned unrelated challenges: %d", cost)
			}
		}
		// A full team feed shares one disputed ancestor. Inspect both
		// access paths after many answers and a single older challenge.
		m := Mission{Forum: true, TeamOnly: true}
		for range maxContext {
			post := Post{ID: ID("post"), Thread: th.ID, Author: "sam", Intent: "finding", Text: "Cohort sizing", Created: tx.Now, ScreenVersion: boardScreenVersion, References: []string{root}}
			tx.save("posts", post.ID, post)
			m.Context = append(m.Context, post.ID)
		}
		for _, open := range []bool{true, false} {
			if !open {
				// Populate the final row with the same synthetic answer used
				// above. This transaction has already filled the posting limit.
				response := "a_1"
				tx.save("posts", response, Post{ID: response, Thread: th.ID, Author: "alex", Intent: "result", Text: "Synthetic response", References: []string{root, "q_1"}, Created: tx.Now})
				tx.exec(`UPDATE ensemble.objections SET answer=$4,disposition='addressed' WHERE tenant=$1 AND space=$2 AND claim=$3 AND objection='q_1'`, tx.Tenant, tx.Space, root, response)
			}
			for _, plan := range []string{"force_generic_plan", "force_custom_plan"} {
				tx.exec("SET LOCAL plan_cache_mode=" + plan)
				prev := reads()
				start := time.Now()
				posts, omitted, _ := tx.expose(&m, Task{Grant: Grant{Forum: true}})
				took := time.Since(start)
				cost := reads() - prev
				if tx.failure != nil {
					return tx.failure
				}
				t.Logf("35,000 challenges · %s · unresolved %t · %d posts omitted · %d rows · %s", plan, open, omitted, cost, took)
				if len(m.Context) != maxContext || len(posts)+omitted != maxContext || open && omitted != maxContext || !open && omitted != 0 {
					t.Fatal("incorrect disputed feed")
				}
				if cost > 256 {
					t.Errorf("scanned unrelated challenges for feed: %d", cost)
				}
			}
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
}
