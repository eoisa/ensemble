package httpapi

import (
	"encoding/json"
	"testing"

	"github.com/eoisa/isa-harness/internal/core"
)

func TestExpenseReviewAcrossReplicas(t *testing.T) {
	a := setup(t)
	ctx, scope := t.Context(), a.workspace.Scope
	create := expect(t, request(a.first, a.user, "POST", "/v1/workspaces/product/missions", `{"goal":"Check the example","budget":2000}`), 200)
	price := func(core.Scope, core.Mission, core.Task) (core.Quote, error) {
		return core.Quote{Provider: "demo/analysis", MaxCost: 40}, nil
	}
	lead, err := a.store.Claim(ctx, scope, price)
	if err != nil {
		t.Fatal(err)
	}
	team := []core.Assignment{{Role: "analyst", Name: "Measure", Goal: "Measure the cohort"}, {Role: "researcher", Name: "Inspect", Goal: "Inspect the example"}}
	if err = a.store.Complete(ctx, lead, core.Outcome{Action: core.Action{Kind: "fork", Team: team}}); err != nil {
		t.Fatal(err)
	}
	jobs, err := a.store.ClaimBatch(ctx, scope, price, 2)
	if err != nil || len(jobs) != 2 {
		t.Fatal(err, len(jobs))
	}
	path := "/v1/missions/" + create.ID
	expect(t, request(a.second, a.user, "POST", path+"/commands", `{"action":"pause","revision":1,"generation":1}`), 200)
	path += "/expense-review"
	expect(t, request(a.first, nil, "GET", path, ""), 401)
	expect(t, request(a.first, nil, "GET", path, "", "Authorization", "Bearer "+a.service), 403)
	expect(t, request(a.first, a.user, "GET", path, ""), 403)
	expect(t, request(a.second, a.reviewer, "GET", path, ""), 403)
	response := request(a.first, a.admin, "GET", path, "")
	expect(t, response, 200)
	var r core.ExpenseReview
	if err = json.Unmarshal(response.Body.Bytes(), &r); err != nil || r.Mission != create.ID || r.Maximum != 80 || r.Count != 2 || len(r.Entries) != 2 {
		t.Fatal("missing review", err, r)
	}
	payload, _ := json.Marshal(core.ExpenseAcceptance{Digest: r.Digest, Count: r.Count, Maximum: r.Maximum, Revision: r.Revision, Generation: r.Generation, Reason: "Checked the records", AcceptMaximum: true})
	expect(t, request(a.first, a.user, "POST", path, string(payload)), 403)
	expect(t, request(a.first, a.reviewer, "POST", path, string(payload)), 403)
	expect(t, request(a.second, nil, "POST", path, string(payload), "Authorization", "Bearer "+a.service), 403)
	expect(t, request(a.first, a.admin, "POST", path, string(payload), "Origin", "https://elsewhere.example"), 403)
	expect(t, request(a.first, a.admin, "POST", path, string(payload), "Idempotency-Key", ""), 400)
	first := expect(t, request(a.second, a.admin, "POST", path, string(payload), "Idempotency-Key", "review-1"), 200)
	if first.ID != r.Digest || first.State != "settled" {
		t.Fatal("wrong receipt", first)
	}
	if again := expect(t, request(a.first, a.admin, "POST", path, string(payload), "Idempotency-Key", "review-1"), 200); again != first {
		t.Fatal("replay", again)
	}
	expect(t, request(a.first, a.admin, "POST", path, string(payload)), 409)
}
