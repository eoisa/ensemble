package core

import (
	"fmt"
	"testing"
	"time"
)

// Share the 35,000 synthetic tool approvals. Give the newest 128
// requests the maximum 32 distinct post ranges and older requests
// one unrelated range each. No model or worker activity is claimed.
func seedReviewSources(tx *Tx) error {
	const key = "review_thread"
	tx.save("threads", key, Thread{ID: key, Owner: "sam", Created: tx.Now})
	for lo := 1; lo <= 35000; lo += 5000 {
		tx.exec(`INSERT INTO ensemble.posts(tenant,space,id,data,accepted_at)
  SELECT $1,$2,'review_post_'||i,jsonb_build_object('id','review_post_'||i,
    'thread','review_thread','author','sam','held',false,'allowAgents',true,
    'intent','finding','text','evidence','screenVersion',$3::int,'created',$4::timestamptz),$4
  FROM generate_series($5::int,$5::int+4999) i`, tx.Tenant, tx.Space, boardScreenVersion, tx.Now, lo)
		if tx.failure != nil {
			return fmt.Errorf("seed review posts at %d: %w", lo, tx.failure)
		}
	}
	return nil
}

func checkReviewDraw(t *testing.T, tx *Tx, strategy string) error {
	t.Helper()
	reads := func() int64 {
		var n int64
		tx.read(`SELECT sum(coalesce(idx_tup_fetch,0)+seq_tup_read)::bigint FROM pg_stat_xact_user_tables
   WHERE schemaname='ensemble' AND relname IN ('posts','threads','forum_samples','forum_positions','model_requests')`, &n)
		return n
	}
	before := reads()
	started := time.Now()
	r, err := tx.ReviewForumSample(ForumSampleAction{Action: "draw"})
	if err != nil {
		return err
	}
	ref, ok := tx.openSample()
	var n int
	if _, e := fmt.Sscanf(ref.Source, "review_post_%d", &n); e != nil || !ok || r.ID != ref.ID || n < 30905 || n > 35000 {
		return fmt.Errorf("review outside recent frame %v: %w", ref, e)
	}
	v, err := tx.ForumReview()
	if err != nil {
		return err
	}
	if v.Current == nil || v.Current.Text != "evidence" || v.Current.Truncated || v.Current.ID != r.ID {
		return fmt.Errorf("incorrect excerpt %v", v)
	}
	cost := reads() - before
	t.Logf("%s · forum draw among 4,096 ranges from 35,000 approvals · %d heap rows · %s", strategy, cost, time.Since(started))
	// One point read per post and thread, one votes lookup per post
	// (few previous votes in this test), plus the 128 approvals.
	if cost > 9000 {
		return fmt.Errorf("scanned unrelated approvals or forum history: %d", cost)
	}

	if _, err = tx.ReviewForumSample(ForumSampleAction{Action: "assess", Sample: r.ID, Decision: "clear"}); err != nil {
		return err
	}
	// The newest window has no repeated source. Group the bounded
	// request ranges before probing any post or its current audience.
	before = reads()
	started = time.Now()
	repeated, err := tx.ReviewForumSample(ForumSampleAction{Action: "repeated"})
	if err != nil || repeated.State != "no_repeats" {
		return fmt.Errorf("incorrect repetition draw %v: %v", repeated, err)
	}
	cost = reads() - before
	t.Logf("%s · reuse check among 4,096 unique ranges · %d heap rows · %s", strategy, cost, time.Since(started))
	if cost > 256 {
		return fmt.Errorf("read unrelated rows while looking for reuse: %d", cost)
	}
	for _, page := range []struct{ low, high int }{{34745, 34872}, {34617, 34744}, {1, 24}} {
		if page.low == 1 {
			// Seek near the far end. The query must not read all 34,976
			// newer receipts before inspecting this final partial page.
			tx.saveForumPosition("attempt_worker25")
		}
		before := reads()
		started := time.Now()
		older, err := tx.ReviewForumSample(ForumSampleAction{Action: "earlier"})
		if err != nil {
			return err
		}
		got, ok := tx.openSample()
		n := 0
		if _, e := fmt.Sscanf(got.Source, "review_post_%d", &n); e != nil || !ok || older.ID != got.ID || n < page.low || n > page.high {
			return fmt.Errorf("incorrect earlier window %v: %v", got, e)
		}
		cost := reads() - before
		t.Logf("%s · earlier forum draw %d..%d · %d heap rows · %s", strategy, page.low, page.high, cost, time.Since(started))
		if cost > 800 {
			return fmt.Errorf("read past the page of earlier approvals: %d", cost)
		}
		if _, err = tx.ReviewForumSample(ForumSampleAction{Action: "assess", Sample: older.ID, Decision: "clear"}); err != nil {
			return err
		}
	}
	return tx.failure
}
