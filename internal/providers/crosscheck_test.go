package providers

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/execution"
	"github.com/eoisa/ensemble/internal/testkit"
)

// The lead decisions and specialist replies use scripted transports.
// All three executions, grants, receipts, comparisons and release are real.
func TestIndependentCounts(t *testing.T) {
	path := os.Getenv("ENSEMBLE_TEST_ACTIVATION")
	if testing.Short() || path == "" || os.Getenv("ENSEMBLE_DATABASE_URL") == "" {
		t.Skip("make analysis")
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
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	policy := config.ActivationExample(path, core.Digest(b))
	spec := policy.Spec
	w.Tools = []config.Tool{policy}
	if err := Validate(cfg); err != nil {
		t.Fatal(err)
	}
	owner := core.Principal{Scope: w.Scope, User: "owner"}
	if err := s.Provision(ctx, w.Scope, core.Workspace{ID: w.Space, Name: "Example", Budget: 5000000, MaxWorkers: 32}, testkit.AudienceMembers(owner)); err != nil {
		t.Fatal(err)
	}
	write := func(fn func(*core.Tx) error) {
		t.Helper()
		if err := s.Write(ctx, owner, fn); err != nil {
			t.Fatal(err)
		}
	}
	get := func(id string) core.Mission {
		t.Helper()
		var m core.Mission
		if err := s.View(ctx, owner, func(tx *core.Tx) error { var err error; m, err = tx.Mission(id); return err }); err != nil {
			t.Fatal(err)
		}
		return m
	}
	launch := func(topic, request string) string {
		t.Helper()
		var id string
		in := core.NewMission{Goal: "Choose an onboarding cohort to investigate.", Mode: core.Connected, Deliverable: "report", Providers: []string{"anthropic", "openai"}, Forum: true, TeamOnly: true, Roles: []string{"lead", "analyst"}, Snapshot: spec.Snapshot, Binding: w.Binding(), Budget: 1000000, Tools: []core.ToolSpec{spec}, ToolIDs: []string{spec.Digest()}}
		if request != "" {
			in.TeamOnly = false
			in.Goal = ""
			in.RepeatPost = request
		} else if topic != "" {
			in.Goal = "Check invitation activation independently."
			in.Follow = []string{topic}
			in.TeamOnly = false
		}
		write(func(tx *core.Tx) error { r, err := tx.Create(in); id = r.ID; return err })
		return id
	}
	calls := 0
	var source, dest, original, post string
	g := Gateway{Config: cfg, Transport: roundtrip(func(req *http.Request) (*http.Response, error) {
		calls++
		var frame map[string]any
		if err := json.NewDecoder(req.Body).Decode(&frame); err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(frame)
		text := string(raw)
		anthropic := req.URL.Host == "api.anthropic.com"
		if anthropic != (calls == 2 || calls == 3) {
			t.Fatal("unexpected role route", calls, req.URL.Host)
		}
		if strings.Contains(text, path) || strings.Contains(text, spec.Module) {
			t.Fatal("exposed program location or fingerprint")
		}
		var a core.Action
		switch calls {
		case 1:
			a = core.Action{Kind: "fork", Text: "Measure the cohort gap.", Team: []core.Assignment{{Name: "Activation", Role: "analyst", Goal: "Measure both cohorts."}}}
		case 2:
			a = core.Action{Kind: "invoke", Tool: spec.Key}
		case 3:
			a = core.Action{Kind: "report", Text: "Investigate invitations first."}
		case 4:
			if original == "" || !strings.Contains(text, original) || !strings.Contains(text, "request_check") || !strings.Contains(text, "invitation_missed=260") {
				t.Fatal("missing observed tool evidence")
			}
			a = core.Action{Kind: "request_check", Artifact: original}
		case 5:
			if strings.Contains(text, "request_check") || !strings.Contains(text, "proposed") {
				t.Fatal("request could be forwarded")
			}
			a = core.Action{Kind: "deliver", Text: "Investigate the invitation gap."}
		case 6, 8:
			if calls == 8 {
				var payload map[string]any
				if err := json.Unmarshal([]byte(frame["input"].(string)), &payload); err != nil || len(payload) != 3 || payload["goal"] != core.RepeatGoal || payload["tool"] == nil || payload["forum"] == nil {
					t.Fatal("unreviewed inputs", err, payload)
				}
				for _, v := range []string{"events.csv", source, dest, "fork", "request_check", "direct_started", "investigate"} {
					if strings.Contains(text, v) {
						t.Fatal("unexpected context", v)
					}
				}
			}
			for _, needle := range []string{"repeat_check", "canRepeat", post, "activation"} {
				if needle == "" || !strings.Contains(text, needle) {
					t.Fatal("missing eligible request")
				}
			}
			for _, needle := range []string{"invitation_missed=260", "direct_missed=210", original, "Investigate the invitation gap."} {
				if strings.Contains(text, needle) {
					t.Fatal("prior values, artifact or interpretation sent to repeat lead")
				}
			}
			a = core.Action{Kind: "repeat_check", Post: post}
		case 7:
			if !strings.Contains(text, "agreed") || !strings.Contains(text, "invitation_missed=260") || strings.Contains(text, "request_check") || strings.Contains(text, original) {
				t.Fatal("unverified comparison or further referral")
			}
			a = core.Action{Kind: "deliver", Text: "Reproduced counts using the same program and inputs."}
		default:
			t.Fatal("unexpected model call", calls)
		}
		data, _ := json.Marshal(a)
		result := map[string]any{"model": frame["model"], "id": fmt.Sprintf("crosscheck_%d", calls), "usage": map[string]int{"input_tokens": 1000, "output_tokens": 100}}
		if anthropic {
			result["stop_reason"] = "end_turn"
			result["content"] = []block{{Type: "text", Text: string(data)}}
		} else {
			result["status"] = "completed"
			result["output"] = []map[string]any{{"type": "message", "content": []block{{Type: "output_text", Text: string(data)}}}}
		}
		body, _ := json.Marshal(result)
		return response(string(body), 200), nil
	})}
	e := execution.Engine{Store: s, Pricing: g.Price, Dispatch: g.Dispatch}
	run := func(id string, n int) core.Mission {
		t.Helper()
		for i := range n {
			if err := e.Step(ctx, owner.Scope); err != nil {
				m := get(id)
				t.Fatal(i, err, m.State, m.Result)
			}
		}
		return get(id)
	}
	source = launch("", "")
	first := run(source, 4)
	original = first.Tools[0].Result
	first = run(source, 2)
	if first.State != "delivered" || first.Spent != 15000 || first.CrossCheck == nil || first.CrossCheck.State != "proposed" {
		t.Fatal("missing request", first.State, first.Result, calls)
	}
	post = first.CrossCheck.Post
	write(func(tx *core.Tx) error {
		_, err := tx.Promote(post, "Independently verify these observations.")
		return err
	})
	if err := e.Step(ctx, owner.Scope); !errors.Is(err, core.ErrIdle) {
		t.Fatal("unsponsored work", err)
	}
	dest = launch(first.Topic, "")
	second := run(dest, 3)
	if second.State != "delivered" || second.CrossCheck == nil || second.CrossCheck.State != "agreed" || second.CrossCheck.Original != original || second.CrossCheck.Result == original ||
		second.Spent != 6000 || first.Held+second.Held != 0 || first.Tools[0].Task == second.Tools[0].Task || calls != 7 {
		t.Fatal("bad comparison", second.State, second.Result, calls)
	}
	focused := launch("", post)
	third := run(focused, 2)
	if third.State != "delivered" || third.RepeatPost != post || third.CrossCheck == nil || third.CrossCheck.State != "agreed" || third.CrossCheck.Original != original || third.Spent != 3000 || third.Held != 0 || third.Slots != 1 || calls != 8 || !strings.Contains(third.Result, "invitation_missed=260") || !strings.Contains(third.Result, "identical counts") {
		t.Fatal("comparison not delivered", third.State, third.Result, third.CrossCheck, calls)
	}
	if err := e.Step(ctx, owner.Scope); !errors.Is(err, core.ErrIdle) {
		t.Fatal("unexpected continuation", err)
	}
	if err := s.View(ctx, owner, func(tx *core.Tx) error {
		for _, m := range []core.Mission{first, second, third} {
			audits, err := tx.ToolAudits(m)
			if err != nil {
				return err
			}
			if len(audits) != 1 || audits[0].CrossCheck == nil || audits[0].Counts == nil || audits[0].Attempts != 1 || audits[0].Counts.Artifact != m.Tools[0].Result || !strings.Contains(audits[0].Counts.Body, "invitation_missed=260") {
				t.Fatal("missing evidence")
			}
			if m.ID == first.ID && (audits[0].CrossCheck.State != "shared" || audits[0].Requests != 3) ||
				m.ID == second.ID && (audits[0].CrossCheck.State != "agreed" || audits[0].Requests != 1) || m.ID == third.ID && (audits[0].CrossCheck.State != "agreed" || audits[0].Requests != 0) {
				t.Fatal(audits)
			}
			if m.ID == first.ID {
				seen := map[string]bool{}
				for _, receipt := range audits[0].Replies {
					if receipt.Outcome != "agreed" || receipt.State != "delivered" || receipt.Revision != 1 {
						t.Fatal("unconfirmed reply", receipt)
					}
					seen[receipt.Mission] = true
				}
				if len(seen) != 2 || !seen[second.ID] || !seen[third.ID] || audits[0].MoreChecks {
					t.Fatal("incomplete reverse lookup", seen)
				}
			} else if len(audits[0].Replies) != 0 {
				t.Fatal("another team's result returned to a receiver")
			}
			d, err := tx.Detail(m.ID)
			if err != nil {
				return err
			}
			if len(d.Effects) != 0 || len(d.Tasks) != d.Counts.Accepted {
				t.Fatal("publication or extra work")
			}
			for _, x := range d.Tasks {
				if x.Role != "tool" {
					continue
				}
				in, err := tx.Inputs(x.Attempt)
				if err != nil {
					return err
				}
				if in.Request != nil || len(in.Direct)+len(in.Artifacts)+len(in.Messages) > 0 || in.Snapshot != m.Tools[0].Input {
					t.Fatal("imported data reached tool runner")
				}
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	t.Log("3 separately approved missions · 8 scripted model replies · 3 isolated executions · 4 exact result receipts · 24000 simulated microdollars · no provider or repository traffic")
}

func TestDeviceRepeatPrompt(t *testing.T) {
	k := "activation"
	spec := core.ToolSpec{Key: k, Snapshot: "src_fixed", Purpose: "Count missed activations", Roles: []string{"lead"}, Files: []string{"private-records.csv"}}
	r := &core.CountRequest{Artifact: "art_sensitive", Key: k, Tool: spec.Digest(), Revision: 1}
	p := core.Post{ID: "post_two", Thread: "thread_team", Mission: "mission_sender", Intent: "proposal", AllowAgents: true, Route: "local", CheckRequest: r, AgentSnapshot: spec.Snapshot,
		Text: "An independent run of activation on this product snapshot would help check the counts. The original values are omitted from this request."}
	m := core.Mission{ID: "mission_target", Mode: core.Local, Revision: 1, LocalModel: core.DeviceModel, Forum: true, Topic: "thread_target", Follow: []string{p.Thread}, Goal: core.RepeatGoal, RepeatPost: p.ID, Snapshot: spec.Snapshot,
		Tools: []core.ToolGrant{{ID: r.Tool, ToolSpec: spec}}}
	j := core.Job{Mission: m, Task: core.Task{ID: "lead", Mission: m.ID, Role: "lead", Revision: 1, Grant: core.Grant{Forum: true, Read: true, Plan: true}, History: []string{"private-history"}},
		Posts: []core.Post{p}, Artifacts: []core.Artifact{{ID: r.Artifact, Body: "private-values"}}}
	raw, menu, err := devicePrompt(j)
	if err != nil || len(menu) != 3 || !allowedAction(menu, `{"kind":"repeat_check","post":"post_two"}`) || allowedAction(menu, `{"kind":"repeat_check","post":"post_one"}`) || allowedAction(menu, `{"kind":"invoke","tool":"activation"}`) {
		t.Fatal("wrong choices", err, menu)
	}
	for _, v := range []string{"private-", r.Artifact, r.Tool, p.Mission, p.Thread, m.ID} {
		if strings.Contains(string(raw), v) {
			t.Fatal("leaked context", v)
		}
	}
	j.Posts = append(j.Posts, p)
	if _, _, err := devicePrompt(j); err == nil {
		t.Fatal("accepted additional posts")
	}
}

func TestRequiredPrompt(t *testing.T) {
	policy := config.ActivationExample("/private/tool.wasm", strings.Repeat("a", 64))
	spec := policy.Spec
	grant := core.ToolGrant{ToolSpec: spec, ID: spec.Digest(), Input: strings.Repeat("b", 64)}
	m := core.Mission{ID: "mission_source", Goal: "Measure, then seek confirmation.", Revision: 1, RequireCheck: true, TeamOnly: true, Forum: true, Topic: "thread_owner", Snapshot: spec.Snapshot,
		Mode: core.Local, LocalModel: core.DeviceModel, Deliverable: "report", Tools: []core.ToolGrant{grant}}
	j := core.Job{Mission: m, Task: core.Task{ID: "lead", Mission: m.ID, Role: "lead", Revision: 1, Grant: core.Grant{Read: true, Forum: true, Plan: true}, History: []string{"private-history"}}}
	for _, step := range []string{"invoke", "request_check"} {
		if step == "request_check" {
			g := &j.Mission.Tools[0]
			g.Result, g.Revision, g.Task, g.RequestedBy, g.RequesterRole, g.Parent, g.Attempts = "art_result", 1, "task_tool", "attempt_lead", "lead", "lead", 1
			r := core.ToolResult{ID: g.ID, Input: g.Input, Values: []int64{600, 210, 6500, 400, 260, 3500}}
			body, err := spec.Format(r)
			if err != nil {
				t.Fatal(err)
			}
			j.Artifacts = []core.Artifact{{ID: g.Result, Revision: 1, Mission: m.ID, Kind: "tool", Task: g.Task, Hash: g.ID, Base: g.Source, Body: body, Tool: &core.ToolProof{ToolSpec: spec, ToolResult: r, RequestedBy: g.RequestedBy, RequesterRole: g.RequesterRole, Parent: g.Parent, Attempt: 1}}}
		}
		next := j.Mission.RequiredCheckAction()
		wire, _ := json.Marshal(next)
		raw, menu, err := devicePrompt(j)
		if err != nil || next.Kind != step || len(menu) != 2 || !allowedAction(menu, string(wire)) || !allowedAction(menu, `{"kind":"block","text":"outside scope","category":"outside_scope"}`) || allowedAction(menu, `{"kind":"deliver","text":"OK"}`) {
			t.Fatal(err, next, menu)
		}
		for _, provider := range []string{"openai", "anthropic"} {
			frame, err := connectedRequest(j, nil, config.Route{Provider: provider, Model: "model", MaxInput: 16000, MaxOutput: 500})
			if err != nil {
				t.Fatal(err)
			}
			for _, data := range [][]byte{raw, frame} {
				for _, v := range []string{"/private/tool.wasm", grant.ID, spec.Source, spec.Module, grant.Input, "events.csv"} {
					if strings.Contains(string(data), v) {
						t.Fatal("unexpected context", v)
					}
				}
				if !strings.Contains(string(data), "nextAction") || strings.Contains(string(data), "invitation_missed=260") != (step == "request_check") {
					t.Fatal("missing approved inputs", step)
				}
			}
		}
	}
	j.Artifacts[0].Body += " changed"
	if _, _, err := devicePrompt(j); err == nil {
		t.Fatal("accepted altered result")
	}
}
