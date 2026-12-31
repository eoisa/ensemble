package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
)

func TestInvestigateThroughTwoAPIs(t *testing.T) {
	a := setup(t)
	const path = "/v1/workspaces/product/missions"
	api := func(binding string) http.Handler {
		cfg := &config.Config{Demo: true, Origin: origin, Workspaces: []config.Workspace{a.workspace}}
		h, err := (&Server{Config: cfg, Store: a.store, DeviceBinding: binding}).Handler(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	first, second, changed := api("checked-module"), api("checked-module"), api("other-module")
	prev := expect(t, request(first, a.admin, "POST", path, `{"mode":"local","localModel":"isa-qwen3-4b","goal":"Investigate onboarding","deliverable":"report"}`), 200)
	claim := func() core.Job {
		j, err := a.store.Claim(t.Context(), a.workspace.Scope, func(core.Scope, core.Mission, core.Task) (core.Quote, error) {
			return core.Quote{Provider: "local/" + core.DeviceModel, Account: "local-device", RequestsPerMinute: 96, TokensPerMinute: 96 * 16384, Tokens: 16384, Concurrent: 2}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return j
	}
	lead := claim()
	ref := &core.MissionRef{ID: prev.ID, Revision: lead.Mission.Revision, Generation: lead.Mission.Generation}
	q := core.NewMission{Mode: core.Local, LocalModel: core.DeviceModel, Snapshot: lead.Mission.Snapshot, Goal: "Compare the return path", Budget: lead.Mission.BaseBudget, Deliverable: "report", InvestigationOf: ref}
	body := func() string {
		b, err := json.Marshal(q)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	expect(t, request(first, a.admin, "POST", path, body()), 409)
	if err := a.store.Complete(t.Context(), lead, core.Outcome{Action: core.Action{Kind: "deliver", Text: "Observed a synthetic failure."}}); err != nil {
		t.Fatal(err)
	}
	expect(t, request(second, a.user, "POST", path, body()), 403)
	expect(t, request(changed, a.admin, "POST", path, body()), 403)
	p := link(a, true)
	auth := parseSession(t, exchange(a.second, p, approve(t, a, p.Request)), p.Request).Access
	expect(t, request(first, nil, "POST", path, body(), "Authorization", "Bearer "+auth), 403)
	headers := []string{"Idempotency-Key", core.ID("investigate")}
	reply := expect(t, request(first, a.admin, "POST", path, body(), headers...), 200)
	if reply.ID == prev.ID || reply.State != "running" {
		t.Fatal(reply)
	}
	if same := expect(t, request(second, a.admin, "POST", path, body(), headers...), 200); same.ID != reply.ID {
		t.Fatal("duplicated", same)
	}
	q.Goal = "Try another question"
	expect(t, request(first, a.admin, "POST", path, body(), headers...), 409)
	var d core.Detail
	res := request(second, a.admin, "GET", "/v1/missions/"+prev.ID, "")
	if err := json.Unmarshal(res.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	links := 0
	for _, msg := range d.Messages {
		if msg.Investigation == reply.ID {
			links++
		}
	}
	if links != 1 || d.Mission.State != "delivered" {
		t.Fatal("missing or duplicate link", links)
	}
	j := claim()
	if j.Mission.ID != reply.ID || j.Mission.InvestigationOf == nil || *j.Mission.InvestigationOf != *ref || j.Task.Goal != "Compare the return path" || j.Task.Grant.Edit || j.Task.Grant.Forum {
		t.Fatal("wrong follow-up", j.Task)
	}
}
