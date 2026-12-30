package core

import (
	"os"
	"testing"
)

// Exercise the lookup with a cold planner and a second, far more common
// result in the same workspace. These are fabricated receipts. No request
// was sent and no activity interval can be counted from this fixture.
func TestToolReceiptPath(t *testing.T) {
	if os.Getenv("ISA_SCALE_TEST") != "yes" {
		t.Skip("make scale")
	}
	s := database(t)
	p := seed(t, s)
	id := scaleMission(t, s, p)
	seedTree(t, s, p, id, "running")
	f := ToolFact{Artifact: "rare_counts", Body: "reviewable · direct=210, invitation=260"}
	part := f.Receipt()
	mustWrite(t, s, p, func(tx *Tx) error {
		for _, key := range []string{f.Artifact, "other_counts"} {
			tx.save("artifacts", key, Artifact{ID: key, Mission: id, Revision: 1, Kind: "tool", Created: tx.Now, Body: f.Body}, id)
		}
		tx.exec(`INSERT INTO isa.exposures(tenant,space,id,data)
 SELECT $1,$2,'attempt_worker'||i,$3::jsonb||jsonb_build_object(
 'task','worker'||i,'id','attempt_worker'||i,'attempt','attempt_worker'||i)
 FROM generate_series(1,35000) i`, p.Tenant, p.Space, Exposure{Mission: id, Provider: "local/drill", At: tx.Now, Revision: 1})
		tx.exec(`INSERT INTO isa.model_requests(tenant,space,id,approved_at,data)
 SELECT $1,$2,'attempt_worker'||i,now(),jsonb_build_object(
 'bytes',500,'digest',repeat('0',64),'forum','[]'::jsonb,
 'tools',jsonb_build_array($3::jsonb || jsonb_build_object(
 'artifact',CASE WHEN i<=8 THEN 'rare_counts' ELSE 'other_counts' END,
 'bytes',CASE WHEN i=8 THEN 1 ELSE $4::int END)))
 FROM generate_series(1,35000) i`, p.Tenant, p.Space, part, part.Bytes)
		return tx.failure
	})
	for _, strategy := range []string{"force_custom_plan", "force_generic_plan"} {
		mustWrite(t, s, p, func(tx *Tx) error {
			tx.exec("SET LOCAL plan_cache_mode=" + strategy)
			result := list[ToolAudience](tx, toolRecipients, p.Tenant, p.Space, id, 1, []ToolRead{part}, part.Artifact)
			if tx.failure != nil {
				return tx.failure
			}
			if len(result) != 1 || result[0].Requests != 7 || result[0].Role != "analyst" || result[0].Provider != "local/drill" {
				t.Fatal(result)
			}
			var reads int
			tx.read(`SELECT sum(coalesce(idx_tup_fetch,0)+seq_tup_read)::bigint FROM pg_stat_xact_user_tables
 WHERE schemaname='isa' AND relname IN ('tool_inclusions','model_requests','exposures','tasks')`, &reads)
			t.Logf("%s · 7 exact copies, 1 incomplete and 34,992 unrelated · %d heap rows", strategy, reads)
			if reads > 128 {
				t.Fatal("lookup touched unrelated approvals", reads)
			}
			return tx.failure
		})
	}
}
