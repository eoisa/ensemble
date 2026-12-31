package publication

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/execution"
	"github.com/eoisa/isa-harness/internal/providers"
)

func (s *modelPeers) investigate(v turn) core.Action {
	if len(v.Forum) > 0 || v.MissionTopic != "" || len(v.PriorPatch) > 0 || len(v.FailedCI) > 0 || len(v.Prerequisites) > 0 {
		s.t.Fatal("earlier mission content in follow-up")
	}
	switch v.Role {
	case "lead":
		if s.turns[v.Role] == 1 {
			return core.Action{Kind: "fork", Text: "Check the policy as originally supplied.", Team: []core.Assignment{{Role: "reviewer", Name: "Review the original setting", Goal: "Read welcome.json and report its destination setting."}}}
		}
		if s.turns[v.Role] == 2 {
			// A colleague's conclusion is not source evidence. Have the lead
			// read the approved file independently before the final request.
			return core.Action{Kind: "read", Path: "welcome.json"}
		}
		if len(v.Children) != 1 {
			s.t.Fatal("missing reviewer")
		}
		return core.Action{Kind: "deliver", Text: "Restoration was disabled in the original snapshot. The new change is outside this review."}
	case "reviewer":
		switch s.turns[v.Role] {
		case 1:
			return core.Action{Kind: "read", Path: "welcome.json"}
		case 2:
			if len(v.History) == 0 {
				s.t.Fatal("missing original read")
			}
			return core.Action{Kind: "report", Text: "Restoration is disabled in the supplied source."}
		}
	}
	s.t.Fatal("unexpected report assignment", v.Role)
	return core.Action{}
}

// Reuse the two authenticated replicas and the real, dedicated worker.
// Simulate only the vendor responses. Observe all five sealed model requests.
func hostedInvestigation(t *testing.T, cfg *config.Config, worker *core.Store, user, other browser, prior core.Detail) {
	t.Helper()
	m := prior.Mission
	scope := cfg.Workspaces[0].Scope
	root := "/v1/workspaces/" + scope.Space + "/missions"
	const goal = "Review the original destination setting independently."
	ref := core.MissionRef{ID: m.ID, Revision: m.Revision, Generation: m.Generation}
	in := core.NewMission{Mode: core.Connected, Deliverable: "report", Snapshot: m.Snapshot, Goal: goal, Budget: core.Micro / 4, InvestigationOf: &ref}
	// This tenant has no model routes. Its response must be independent of
	// whether the reference exists in a different workspace.
	other.send(root, in, core.ID("outside"), 403)
	missing, unknown := in, ref
	unknown.ID = core.ID("mission")
	missing.InvestigationOf = &unknown
	other.send(root, missing, core.ID("unknown"), 403)
	user.send(root, missing, core.ID("missing"), 404)
	more := in
	more.Budget = m.BaseBudget + 1
	user.send(root, more, core.ID("increase"), 403)
	more = in
	more.Forum = true
	user.send(root, more, core.ID("forum"), 403)
	previewURL := "/v1/workspaces/" + scope.Space + "/mission-preview"
	other.send(previewURL, in, core.ID("outside"), 403)
	var preview core.LaunchPreview
	if err := json.Unmarshal(user.send(previewURL, in, core.ID("preview"), 200), &preview); err != nil ||
		preview.ID == "" || preview.Mode != core.Connected || preview.Budget != in.Budget || preview.Snapshot != m.Snapshot ||
		preview.Publish || preview.Forum || preview.LeadReserve < 1 || preview.LeadReserve > in.Budget || preview.LocalCalls != 0 {
		t.Fatal("invalid preview for a connected report", err, preview)
	}
	pools := map[int]bool{}
	for _, r := range preview.Routes {
		if r.Role == "builder" || r.Price <= 0 || r.Tokens <= 0 || r.Provider == "" || r.Pool < 1 {
			t.Fatal("unexpected report route", r)
		}
		pools[r.Pool] = true
	}
	if len(pools) != 2 {
		t.Fatal("expected both model accounts", preview.Routes)
	}
	in.PreviewID = preview.ID
	changed := in
	changed.Budget--
	user.send(root, changed, core.ID("changed"), 400)
	id := user.once(root, in)
	if id == m.ID {
		t.Fatal("reused parent identifier")
	}
	path := "/v1/missions/" + id
	other.send(path, nil, "", 404)
	peers := &modelPeers{report: true, t: t, turns: map[string]int{}}
	peers.inspect = func(raw []byte, turn turn) {
		for _, private := range []string{m.Goal, m.ID, m.Topic, m.Candidate, m.Result, "Invitation restoration is disabled in this policy."} {
			if private != "" && bytes.Contains(raw, []byte(private)) {
				t.Fatal("previous mission data reached the transport")
			}
		}
		if err := worker.View(t.Context(), core.Principal{Scope: scope, User: m.Owner}, func(tx *core.Tx) error {
			v, err := tx.Detail(id)
			if err != nil {
				return err
			}
			for _, charge := range v.Expenses {
				if charge.State != "held" {
					continue
				}
				actual, err := tx.Inputs(charge.Attempt)
				if err != nil {
					return err
				}
				if actual.Request == nil || actual.Request.Digest != core.Digest(raw) || len(actual.Request.Forum) > 0 || len(actual.Sources) > 0 {
					return errors.New("unapproved request")
				}
				return nil
			}
			return errors.New("no reservation before model call")
		}); err != nil {
			t.Fatal(err)
		}
	}
	g := providers.Gateway{Config: cfg, Transport: peers}
	check := execution.Engine{Store: worker, Pricing: g.Price, Dispatch: g.Dispatch}
	var d core.Detail
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		err := check.Step(t.Context(), scope)
		if err != nil && !errors.Is(err, core.ErrIdle) {
			t.Fatal(err)
		}
		if err := json.Unmarshal(user.send(path, nil, "", 200), &d); err != nil {
			t.Fatal(err)
		}
		if d.Mission.State != "running" {
			break
		}
		if errors.Is(err, core.ErrIdle) {
			time.Sleep(50 * time.Millisecond)
		}
	}
	n := d.Mission
	if n.State != "delivered" || n.PreviewID != preview.ID || n.InvestigationOf == nil || *n.InvestigationOf != ref || n.Goal != goal || n.Budget != in.Budget || n.Spent <= 0 || n.Spent > n.Budget || n.Held != 0 ||
		n.Forum || n.Publish || n.Topic != "" || n.Candidate != "" || len(d.Effects) != 0 || !bytes.Contains([]byte(n.Result), []byte("welcome.json · 0–")) || peers.open != 3 || peers.claude != 2 || d.Counts.Accepted != 2 || len(d.Expenses) != 5 {
		t.Fatal("incomplete or overbroad report", n.State, n.Result, peers.open, peers.claude, n.Spent)
	}
	for _, e := range d.Expenses {
		if e.State != "settled" {
			t.Fatal(e.State)
		}
	}
	other.send(path+"/messages", nil, "", 404)
	t.Logf("Independent report after publication · 2 API replicas, 3 Responses and 2 Messages requests, %d simulated microdollars, no new repository calls", n.Spent)
}
