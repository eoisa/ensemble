package core

import (
	"fmt"
	"os"
	"testing"
)

// Exercise the lookup with a cold planner and a second, far more common
// result in the same workspace. These are fabricated receipts. No request
// was sent and no activity interval can be counted from this fixture.
func TestToolReceiptPath(t *testing.T) {
	if os.Getenv("ENSEMBLE_SCALE_TEST") != "yes" {
		t.Skip("make scale")
	}
	s := database(t)
	p := seed(t, s)
	id := scaleMission(t, s, p)
	seedTree(t, s, p, id, "running")
	f := ToolFact{Artifact: "rare_counts", Body: "reviewable · direct=210, invitation=260"}
	part := f.Receipt()
	reads := func(tx *Tx) int64 {
		var n int64
		tx.read(`SELECT sum(coalesce(idx_tup_fetch,0)+seq_tup_read)::bigint FROM pg_stat_xact_user_tables
 WHERE schemaname='ensemble' AND relname IN ('tool_inclusions','artifacts','model_requests','exposures','expenses','tasks')`, &n)
		return n
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		for _, key := range []string{f.Artifact, "other_counts"} {
			tx.save("artifacts", key, Artifact{ID: key, Mission: id, Revision: 1, Kind: "tool", Created: tx.Now, Body: f.Body}, id)
		}
		tx.exec(`INSERT INTO ensemble.exposures(tenant,space,id,data)
 SELECT $1,$2,'attempt_worker'||i,$3::jsonb||jsonb_build_object(
 'task','worker'||i,'id','attempt_worker'||i,'attempt','attempt_worker'||i)
 FROM generate_series(1,35000) i`, p.Tenant, p.Space, Exposure{Mission: id, Provider: "local/drill", At: tx.Now, Revision: 1})
		if tx.failure != nil {
			return fmt.Errorf("seed tool exposures: %w", tx.failure)
		}
		// Model starts in Store.returns use the primary-key preference
		// and at most MaxBatch approvals per statement. Exercise the
		// same path for all four receipt foreign keys, including probes
		// from the trigger. Keep the ordinary timeout and cold statistics.
		if err := seedReviewSources(tx); err != nil {
			return err
		}
		tx.settlementKeys()
		before := reads(tx)
		for lo := 1; lo <= 35000; lo += MaxBatch {
			hi := min(35000, lo+MaxBatch-1)
			tx.exec(`INSERT INTO ensemble.model_requests(tenant,space,id,approved_at,data)
 SELECT $1,$2,'attempt_worker'||i,now()-(35000-i)*interval '1 second',jsonb_build_object(
 'bytes',5000,'digest',repeat('0',64),'forum',
 (SELECT jsonb_agg(jsonb_build_object('id','review_post_'||n,'bytes',8,'total',8))
 FROM generate_series(CASE WHEN i>34872 THEN 35001-(35001-i)*32 ELSE i END,
                      CASE WHEN i>34872 THEN 35000-(35000-i)*32 ELSE i END) n),
 'tools',jsonb_build_array($3::jsonb || jsonb_build_object(
 'artifact',CASE WHEN i<=8 THEN 'rare_counts' ELSE 'other_counts' END,
 'bytes',CASE WHEN i=8 THEN 1 ELSE $4::int END)))
 FROM generate_series($5::int,$6::int) i`, p.Tenant, p.Space, part, part.Bytes, lo, hi)
			if tx.failure != nil {
				return fmt.Errorf("seed tool requests %d..%d: %w", lo, hi, tx.failure)
			}
			if hi == 4096 || hi == 35000 {
				cost := reads(tx) - before
				t.Logf("%d approvals and tool inclusions · %d heap rows", hi, cost)
				if cost > int64(hi)*8 {
					return fmt.Errorf("excessive tool approval reads at row %d: %d", hi, cost)
				}
			}
		}
		return tx.failure
	})
	for _, strategy := range []string{"force_custom_plan", "force_generic_plan"} {
		mustWrite(t, s, p, func(tx *Tx) error {
			tx.exec("SET LOCAL plan_cache_mode=" + strategy)
			before := reads(tx)
			result := list[ToolAudience](tx, toolRecipients, p.Tenant, p.Space, id, 1, []ToolRead{part}, part.Artifact)
			if tx.failure != nil {
				return tx.failure
			}
			if len(result) != 1 || result[0].Requests != 7 || result[0].Role != "analyst" || result[0].Provider != "local/drill" {
				t.Fatal(result)
			}
			cost := reads(tx) - before
			t.Logf("%s · 7 exact copies, 1 incomplete and 34,992 unrelated · %d heap rows", strategy, cost)
			if cost > 128 {
				t.Fatal("lookup touched unrelated approvals", cost)
			}
			return checkReviewDraw(t, tx, strategy)
		})
	}
}
