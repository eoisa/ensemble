package core

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
	"time"
)

// This fixture exercises accounting after a large interruption, not the
// number of running tools, vendor traffic or provider invoice accuracy.
func TestExpenseReviewBurst(t *testing.T) {
	if os.Getenv("ENSEMBLE_SCALE_TEST") != "yes" {
		t.Skip("use make expense-drill")
	}
	const attempts = 35000
	const unit = 7
	a, b := database(t), database(t)
	p := seed(t, a)
	id := scaleMission(t, a, p)
	seedTreeWithReservation(t, a, p, id, "running", unit)
	mustWrite(t, a, p, func(tx *Tx) error {
		m, err := tx.Mission(id)
		if err != nil {
			return err
		}
		tx.exec(`INSERT INTO ensemble.exposures(tenant,space,id,data)
   SELECT $1,$2,id,jsonb_build_object('id',id,'attempt',id,'task',data->>'task','provider',data->>'provider','mission',$3::text,'revision',1)
   FROM ensemble.expenses WHERE tenant=$1 AND space=$2 AND mission=$3`, p.Tenant, p.Space, id)
		m.Held += attempts * unit
		tx.Workspace.Held += attempts * unit
		tx.putMission(&m)
		return tx.failure
	})
	runCommand(t, a, p, id, Control{Action: "pause"})
	before := stopRecord(t, b, p, id, 0, "")
	if before.Assigned != attempts || before.UnknownBills != attempts || before.AtRisk != attempts*unit {
		t.Fatal("missing initial liability", before.Assigned, before.UnknownBills, before.AtRisk)
	}
	seen := map[string]bool{}
	var reviews, commits []time.Duration
	bytes := 0
	for len(seen) < attempts {
		started := time.Now()
		page := reviewPage(t, b, p, id)
		reviews = append(reviews, time.Since(started))
		n := min(attempts-len(seen), ExpenseReviewLimit)
		if page.Count != n || len(page.Entries) != n || page.Maximum != int64(n)*unit || page.More != (n+len(seen) < attempts) {
			t.Fatal("wrong review page", n, page.Count, page.Maximum)
		}
		for _, e := range page.Entries {
			if seen[e.Attempt] || e.Revision != 1 || e.Reserved != unit {
				t.Fatal("repeated or inconsistent entry", e.Attempt)
			}
			seen[e.Attempt] = true
		}
		blob, err := json.Marshal(page)
		if err != nil {
			t.Fatal(err)
		}
		bytes = max(bytes, len(blob))
		started = time.Now()
		if err := commitReview(t, a, p, id, ID("review"), acceptReview(page)); err != nil {
			t.Fatal(err)
		}
		commits = append(commits, time.Since(started))
		if err := b.View(t.Context(), p, func(tx *Tx) error {
			var ok bool
			tx.read(`SELECT bills=$4 AND bill_limit=$5 FROM ensemble.owner_attention WHERE tenant=$1 AND space=$2 AND mission=$3`, &ok, p.Tenant, p.Space, id, attempts-len(seen), (attempts-len(seen))*unit)
			if !ok || tx.Workspace.Held != int64((attempts-len(seen))*unit) || tx.Workspace.Spent != int64(len(seen)*unit) {
				t.Fatal("stale accounting", len(seen), tx.Workspace.Held, tx.Workspace.Spent, tx.failure)
			}
			return tx.failure
		}); err != nil {
			t.Fatal(err)
		}
	}
	m := inspect(t, a, p, id).Mission
	after := stopRecord(t, b, p, id, 0, "")
	if m.Spent != attempts*unit || m.Held != 0 || m.State != "paused" || m.Generation != before.Generation || after.Returned != 0 || after.Maximum != attempts || after.UnknownBills != 0 || after.AtRisk != 0 || after.LastReturn != nil {
		t.Fatal("wrong final accounting", m.State, m.Spent, m.Held, after.Maximum, after.UnknownBills)
	}
	slices.Sort(reviews)
	slices.Sort(commits)
	t.Logf("%d synthetic holds · %d decisions · largest preview %d bytes · median / max preview %v / %v · median / max confirmation %v / %v", attempts, len(reviews), bytes, reviews[len(reviews)/2], slices.Max(reviews), commits[len(commits)/2], slices.Max(commits))
}
