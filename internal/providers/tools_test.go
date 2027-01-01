package providers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/execution"
	"github.com/eoisa/ensemble/internal/fixture"
	"github.com/eoisa/ensemble/internal/testkit"
)

// Route two model protocols through a local transport. Only the WASI
// program, storage, admission, request seals and result assembly are real.
func TestAnalysisWorkflow(t *testing.T) {
	path := os.Getenv("ENSEMBLE_TEST_ACTIVATION")
	if testing.Short() || path == "" || os.Getenv("ENSEMBLE_DATABASE_URL") == "" {
		t.Skip("use make analysis")
	}
	ctx := t.Context()
	s, err := core.Open(ctx, os.Getenv("ENSEMBLE_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Pool.Close()
	cfg := configs(t)
	w := &cfg.Workspaces[0]
	w.Routes["analyst"] = w.Routes["builder"]
	original := w.Binding()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	policy := config.ActivationExample(path, core.Digest(b))
	w.Tools = []config.Tool{policy}
	if err = Validate(cfg); err != nil || w.Binding() == original {
		t.Fatal("unbound configuration", err)
	}
	p := core.Principal{Scope: w.Scope, User: "owner"}
	if err = s.Provision(ctx, w.Scope, core.Workspace{ID: w.Space, Name: "Example", Budget: 5_000_000, MaxWorkers: 32}, testkit.AudienceMembers(p)); err != nil {
		t.Fatal(err)
	}
	audience := testkit.NewAudienceFor(t, s, p, policy.Spec.Snapshot)
	var id string
	if err = s.Write(ctx, p, func(tx *core.Tx) error {
		spec := policy.Spec
		r, err := tx.Create(core.NewMission{Goal: "Choose an onboarding cohort to investigate.", Mode: core.Connected, Deliverable: "report", Providers: []string{"anthropic", "openai"}, Forum: true, Follow: []string{audience.Topic}, Roles: []string{"lead", "analyst"}, Snapshot: spec.Snapshot, Binding: w.Binding(), Budget: 1_000_000, Tools: []core.ToolSpec{spec}, ToolIDs: []string{spec.Digest()}})
		id = r.ID
		return err
	}); err != nil {
		t.Fatal(err)
	}
	const answer = "Investigate invitation returns. Check the redirect after sign-in."
	calls := 0
	g := Gateway{Config: cfg, Transport: roundtrip(func(req *http.Request) (*http.Response, error) {
		calls++
		var frame map[string]any
		if err := json.NewDecoder(req.Body).Decode(&frame); err != nil {
			t.Fatal(err)
		}
		anthropic := req.URL.Host == "api.anthropic.com"
		if anthropic != (calls == 2 || calls == 3) {
			t.Fatal("unexpected route", calls, req.URL.Host)
		}
		raw, _ := json.Marshal(frame)
		body := string(raw)
		audience.Check(t, raw, false)
		if !strings.Contains(body, audience.Aggregate) || !strings.Contains(body, audience.Output) {
			t.Fatalf("missing authorized summary in request %d", calls)
		}
		if strings.Contains(body, path) || strings.Contains(body, policy.Spec.Module) {
			t.Fatal("disclosed program location or deployment fingerprint")
		}
		for _, text := range []string{"direct_missed=210", "invitation_missed=260", "invitation_rate_bps=3500"} {
			if strings.Contains(body, text) != (calls >= 3) {
				t.Fatal("tool receipt missing or premature", text, calls)
			}
		}
		if strings.Contains(body, "Count missed first projects") != (calls <= 2) {
			t.Fatal("inconsistent tool menu", calls)
		}
		a := core.Action{}
		switch calls {
		case 1:
			a = core.Action{Kind: "fork", Text: "Measure activation.", Team: []core.Assignment{{Name: "Activation", Role: "analyst", Goal: "Compare both cohorts."}}}
		case 2:
			a = core.Action{Kind: "invoke", Tool: "activation"}
		case 3:
			a = core.Action{Kind: "report", Text: "Investigate invitations first."}
		case 4:
			a = core.Action{Kind: "deliver", Text: answer}
		default:
			t.Fatal("unexpected model request", calls)
		}
		data, _ := json.Marshal(a)
		result := map[string]any{"model": frame["model"], "id": fmt.Sprintf("analysis_%d", calls), "usage": map[string]int{"input_tokens": 1000, "output_tokens": 100}}
		if anthropic {
			result["stop_reason"] = "end_turn"
			result["content"] = []block{{Type: "text", Text: string(data)}}
		} else {
			result["status"] = "completed"
			result["output"] = []map[string]any{{"type": "message", "content": []block{{Type: "output_text", Text: string(data)}}}}
		}
		b, _ := json.Marshal(result)
		return response(string(b), 200), nil
	})}
	e := execution.Engine{Store: s, Pricing: g.Price, Dispatch: g.Dispatch}
	for n := range 5 {
		if err = e.Step(ctx, p.Scope); err != nil {
			t.Fatal(n, err)
		}
	}
	err = s.View(ctx, p, func(tx *core.Tx) error {
		d, err := tx.Detail(id)
		if err != nil {
			return err
		}
		rendered, err := json.Marshal(d)
		if err != nil {
			return err
		}
		audience.Check(t, rendered, false)
		m := d.Mission
		if m.State != "delivered" || calls != 4 || m.Spent != 12000 || m.Held != 0 || len(d.Effects) != 0 || len(d.Tasks) != 3 ||
			!strings.HasSuffix(m.Result, "Model interpretation · verify before relying on it\n"+answer) ||
			!strings.Contains(m.Result, "invitation_missed=260") {
			t.Fatal(calls, m.State, m.Spent, m.Result)
		}
		audits, err := tx.ToolAudits(m)
		if err != nil || len(audits) != 1 || audits[0].Requests != 2 || len(audits[0].Audience) != 2 || audits[0].Audience[0].Role != "analyst" || audits[0].Audience[1].Role != "lead" {
			t.Fatal("wrong audience", audits, err)
		}
		g := m.Tools[0]
		last := d.Messages[len(d.Messages)-1]
		if g.Attempts != 1 || g.Result == "" || g.RequesterRole != "analyst" || len(last.Evidence) != 1 || last.Evidence[0] != g.Result {
			t.Fatal("incomplete chain", g, last)
		}
		projected, _ := policy.Spec.Project(fixture.Source())
		seen := 0
		for _, x := range d.Tasks {
			in, err := tx.Inputs(x.Attempt)
			if err != nil {
				return err
			}
			if x.Role == "tool" {
				if in.Request != nil || in.Snapshot != projected.Hash() || len(in.Direct)+len(in.Artifacts)+len(in.Messages) > 0 || x.Artifact != g.Result {
					t.Fatal("unsafe input", in)
				}
			} else if len(in.ForumInputs) != 1 || in.ForumInputs[0].ID != audience.Output || in.ForumInputs[0].AgentSnapshot != policy.Spec.Snapshot || in.ForumInputs[0].AgentVersion != fixture.Source().Hash() || in.ForumInputs[0].Route != "models" {
				t.Fatal("wrong restriction on selected finding", in.ForumInputs)
			} else if in.Request == nil || len(in.Request.Forum) != 1 || in.Request.Forum[0].ID != audience.Output || len(in.Request.Tools) != 1 || in.Request.Tools[0].Artifact != g.Result {
				t.Fatal("missing count receipt", x.Role)
			}
			for _, a := range d.Artifacts {
				if a.Tool != nil && a.Task == x.ID {
					if a.ID != g.Result || a.Tool.RequestedBy != g.RequestedBy || a.Author != x.Attempt || a.Tool.Module != policy.Spec.Module ||
						a.Tool.Input != projected.Hash() || !strings.Contains(a.Body, "invitation_rate_bps=3500") {
						t.Fatal("bad proof", a)
					}
					seen++
				}
			}
		}
		if seen != 1 {
			t.Fatal("wrong number of proofs", seen)
		}
		t.Logf("4 model requests with the reviewed aggregate only, 1 isolated call, 2 sealed findings, %d simulated microdollars, no external writes", m.Spent)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
