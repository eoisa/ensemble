package core

import (
	"errors"
	"os"
	"testing"
	"time"
)

// A reviewer without access to the first 24,000 private reports must
// still be able to open the first public page and get an exact count.
func TestOversightBurst(t *testing.T) {
	if os.Getenv("ENSEMBLE_SCALE_TEST") != "yes" {
		t.Skip("make scale")
	}
	s := database(t)
	p := seed(t, s)
	rollback := errors.New("end oversight load")
	err := s.Write(t.Context(), p, func(tx *Tx) error {
		tx.exec("SET LOCAL plan_cache_mode=force_generic_plan")
		for _, id := range []string{"private", "public"} {
			tx.save("threads", id, Thread{ID: id, Owner: p.User, Members: []string{p.User}, Private: id == "private", Created: tx.Now})
		}
		tx.exec(`INSERT INTO ensemble.posts(tenant,space,id,data)
     SELECT $1,$2,'post_'||n,jsonb_build_object('id','post_'||n,'thread',CASE WHEN n<=24000 THEN 'private' ELSE 'public' END,
      'author','alex','intent','finding','text','synthetic report target','created',$3::timestamptz)
     FROM generate_series(1,35000) n`, p.Tenant, p.Space, tx.Now)
		reads := func(tables ...string) int64 {
			var v int64
			tx.read(`SELECT sum(coalesce(idx_tup_fetch,0)+seq_tup_read)::bigint FROM pg_stat_xact_user_tables WHERE schemaname='ensemble' AND relname=ANY($1::text[])`, &v, tables)
			return v
		}
		baseline := reads("posts")
		for i := 1; i <= 35000; i += 250 {
			tx.exec(`INSERT INTO ensemble.incidents(tenant,space,id,data)
     SELECT $1,$2,'incident_'||n,jsonb_build_object('id','incident_'||n,'source','post_'||n,
      'category','accuracy','reason','Review this claim','actor','sam','state','open',
      'missions','[]'::jsonb,'created',$3::timestamptz+n*interval '1 microsecond')
      FROM generate_series($4::int,$4+249) n`, p.Tenant, p.Space, tx.Now, i)
			if tx.failure != nil {
				return tx.failure
			}
			if i == 1 && reads("posts")-baseline > 250*8 {
				t.Fatal("unbounded registration on first 250 reports")
			}
		}
		posts := reads("posts") - baseline
		if posts > 35000*8 {
			t.Fatal("unbounded post lookups", posts)
		}
		t.Logf("35,000 cases · registration read %d source rows", posts)
		count := func() int64 { return reads("incidents", "threads", "reviews") }
		before := count()
		if _, err := tx.Report("post_35000", "accuracy"); err != nil {
			return err
		}
		if r := count() - before; r > 64 {
			t.Fatal("duplicate report scanned", r)
		}
		for _, role := range []string{"admin", "security"} {
			n, first := 35000, "incident_1"
			if role == "security" {
				tx.Actor = Member{ID: "zoe", Role: role}
				n = 11000
				first = "incident_24001"
			}
			before := count()
			start := time.Now()
			got, err := tx.Cases("open", "")
			elapsed := time.Since(start)
			if err != nil || len(got.Items) != InboxLimit || got.Open != n || got.Items[0].ID != first {
				t.Fatal(got, err, tx.failure)
			}
			pageReads := count() - before
			if pageReads > 256 {
				t.Fatal("unbounded incident reads", role, pageReads)
			}
			t.Logf("35,000 cases · %s · page reads %d in %v", role, pageReads, elapsed)
			before = count()
			start = time.Now()
			if tx.openIncident("uninvolved") {
				t.Fatal("unrelated alert blocked work")
			}
			elapsed = time.Since(start)
			checkReads := count() - before
			if checkReads > 64 {
				t.Fatal("unbounded check reads", role, checkReads)
			}
			t.Logf("35,000 cases · %s · publication check reads %d in %v", role, checkReads, elapsed)
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
}
