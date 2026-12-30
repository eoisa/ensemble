package core

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/fixture"
)

func toolSpec() ToolSpec {
	s := fixture.Source()
	return ToolSpec{Key: "activation", Purpose: "Count missed activations", Snapshot: s.ID, Source: s.Hash(), Module: Digest([]byte("synthetic")), Roles: []string{"lead", "analyst"}, Files: []string{"events.csv"}, Fields: []string{"direct", "invitation"}}
}
func grantTool(t *testing.T, s *Store, p Principal) string {
	t.Helper()
	spec := toolSpec()
	var id string
	mustWrite(t, s, p, func(tx *Tx) error {
		r, err := tx.Create(NewMission{Goal: "Improve activation", LocalModel: DeviceModel, Binding: "offline", Tools: []ToolSpec{spec}, ToolIDs: []string{spec.Digest()}, Forum: true})
		id = r.ID
		return err
	})
	return id
}

func toolPricing(p Scope, m Mission, x Task) (Quote, error) {
	if x.Role == "tool" {
		return m.ToolQuote(x)
	}
	return devicePrice(p, m, x)
}

func toolNext(t *testing.T, s *Store, p Principal) Job {
	t.Helper()
	j, err := s.Claim(t.Context(), p.Scope, toolPricing)
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func toolAnswer(j Job) Outcome {
	return Outcome{Action: Action{Kind: "counts"}, Tool: &ToolResult{ID: j.Task.Tool, Input: j.Snapshot.Hash(), Values: []int64{210, 260}}}
}

func TestToolChild(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := grantTool(t, s, p)
	owner := toolNext(t, s, p)
	if len(owner.Mission.AvailableTools(owner.Task)) != 1 {
		t.Fatal("missing tool menu")
	}
	complete(t, s, owner, Action{Kind: "invoke", Tool: "activation"}, 0)
	j := toolNext(t, s, p)
	g := j.Mission.Tools[0]
	input, err := j.ToolInput(toolSpec())
	if err != nil || j.Task.Role != "tool" || j.Task.Parent != owner.Task.ID || g.RequestedBy != owner.Task.Attempt || g.Attempts != 1 ||
		g.Task != j.Task.ID || j.Reservation != 0 || j.Mission.DeviceTurns != 1 || j.Task.Grant.Read || len(j.Snapshot.Files) != 1 ||
		j.Snapshot.Files["events.csv"] != fixture.Source().Files["events.csv"] || Digest(input) != j.Snapshot.Hash() {
		t.Fatal("wrong child or authorized projection", err, j.Task)
	}
	if err = s.CompleteReports(t.Context(), []Job{j}, []Outcome{{Action: Action{Kind: "report", Text: "replacement"}}}); err == nil {
		t.Fatal("tool impersonated an agent")
	}
	changed := j
	changed.Snapshot.Files = fixture.Source().Files
	if _, err = changed.ToolInput(toolSpec()); err == nil || s.Renew(t.Context(), changed) == nil {
		t.Fatal("granted more files")
	}
	if _, err = s.CheckIn(t.Context(), []Job{j}); err != nil {
		t.Fatal(err)
	}
	peer := seed(t, s)
	if err = s.View(t.Context(), peer, func(tx *Tx) error { _, e := tx.Mission(id); return e }); !errors.Is(err, ErrMissing) {
		t.Fatal("peer could open job", err)
	}
	runCommand(t, s, p, id, Control{Action: "pause"})
	if s.Renew(t.Context(), j) == nil || !errors.Is(s.Complete(t.Context(), j, toolAnswer(j)), ErrStale) {
		t.Fatal("stale worker authorized")
	}
	runCommand(t, s, p, id, Control{Action: "resume"})
	replacement := toolNext(t, s, p)
	if replacement.Task.ID != j.Task.ID || replacement.Task.Attempt == j.Task.Attempt || replacement.Mission.Tools[0].Attempts != 2 {
		t.Fatal("replacement not bound")
	}
	if _, err = s.CheckIn(t.Context(), []Job{replacement}); err != nil {
		t.Fatal(err)
	}
	if err = s.Complete(t.Context(), replacement, toolAnswer(replacement)); err != nil {
		t.Fatal(err)
	}
	lead := toolNext(t, s, p)
	facts := lead.ToolFacts()
	if lead.Task.ID != owner.Task.ID || len(lead.Mission.AvailableTools(lead.Task)) != 0 || len(facts) != 1 || facts[0].Body != "activation · direct=210, invitation=260" || facts[0].Artifact != lead.Mission.Tools[0].Result || lead.Mission.DeviceTurns != 2 {
		t.Fatal("missing accepted tool fact", facts, lead.Mission.Tools)
	}
	receipt := ModelRequest{Digest: Digest([]byte("body")), Bytes: 500, Forum: []PostRange{}, Tools: []ToolRead{facts[0].Receipt()}}
	j = lead
	j.Request = &receipt
	j.Request.Tools[0].Bytes--
	if _, err = s.CheckIn(t.Context(), []Job{j}); err == nil {
		t.Fatal("truncated evidence accepted")
	}
	j.Request.Tools[0].Bytes++
	if _, err = s.CheckIn(t.Context(), []Job{j}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CheckIn(t.Context(), []Job{j}); err == nil {
		t.Fatal("duplicate dispatch")
	}
	answer := questionAnswer(t, s, p, id, Question{Revision: 1, Text: "Which models received the activation tool results?"})
	if !strings.Contains(answer.Text, "local/"+DeviceModel+" · lead · 1 approved request") || strings.Contains(answer.Text, "verdict") || strings.Contains(answer.Text, "synthetic journey") || !strings.Contains(answer.Text, facts[0].Body) || !slices.Equal(answer.Evidence, []string{facts[0].Artifact}) {
		t.Fatal("uncited tool result", answer)
	}
	if err = s.View(t.Context(), Principal{Scope: p.Scope, User: "sam"}, func(tx *Tx) error { _, err := tx.ToolAudits(lead.Mission); return err }); !errors.Is(err, ErrDenied) {
		t.Fatal("member saw the operator ledger", err)
	}
	if err = s.View(t.Context(), Principal{Scope: p.Scope, User: "zoe"}, func(tx *Tx) error {
		m := lead.Mission
		m.Withheld = m.Revision
		if _, err := tx.ToolAudits(m); !errors.Is(err, ErrMissing) {
			t.Fatal("held evidence visible")
		}
		m.Withheld = 0
		m.Revision++
		later, err := tx.ToolAudits(m)
		if err != nil || len(later) != 1 || later[0].State != "unused" || later[0].Counts != nil || later[0].Requests != 0 {
			t.Fatal("receipt crossed a revision", err, later)
		}
		audit, err := tx.ToolAudits(lead.Mission)
		if err != nil || len(audit) != 1 || len(audit[0].Audience) != 1 || audit[0].Requests != 1 {
			t.Fatal("wrong number of sealed inputs", audit, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	complete(t, s, lead, Action{Kind: "invoke", Tool: "activation"}, 0)
	if current := inspect(t, s, p, id); current.Mission.Tools[0].Attempts != 2 || current.Mission.State != "running" {
		t.Fatal("concurrent duplicate created new work or blocked the mission")
	}
}

func TestToolHardBounds(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := grantTool(t, s, p)
	complete(t, s, toolNext(t, s, p), Action{Kind: "invoke", Tool: "activation"}, 0)
	for k := 1; k <= ToolAttempts; k++ {
		j := toolNext(t, s, p)
		if j.Mission.Tools[0].Attempts != k {
			t.Fatal("missing reservation")
		}
		runCommand(t, s, p, id, Control{Action: "pause"})
		runCommand(t, s, p, id, Control{Action: "resume"})
	}
	if _, err := s.Claim(t.Context(), p.Scope, toolPricing); !errors.Is(err, ErrIdle) {
		t.Fatal("another attempt", err)
	}
	d := inspect(t, s, p, id)
	if d.Mission.State != "blocked" || d.Mission.Tools[0].Attempts != ToolAttempts || d.Mission.Tools[0].Result != "" {
		t.Fatal(d.Mission.State)
	}
}

func TestToolAuthority(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	for _, vary := range []func(*Principal, *NewMission){
		func(p *Principal, _ *NewMission) { p.User = "sam" },
		func(_ *Principal, in *NewMission) { in.LocalModel = "" },
		func(_ *Principal, in *NewMission) { in.Tools = nil },
		func(_ *Principal, in *NewMission) { in.Tools[0].Module = Digest([]byte("other")) },
		func(_ *Principal, in *NewMission) {
			in.Tools[0].Source = Digest([]byte("other"))
			in.ToolIDs[0] = in.Tools[0].Digest()
		},
		func(_ *Principal, in *NewMission) {
			in.Tools[0].Files = []string{"absent"}
			in.ToolIDs[0] = in.Tools[0].Digest()
		},
		func(_ *Principal, in *NewMission) {
			in.Tools[0].Roles = []string{"verifier"}
			in.ToolIDs[0] = in.Tools[0].Digest()
		},
		func(_ *Principal, in *NewMission) {
			in.Tools = append(in.Tools, in.Tools[0])
			in.ToolIDs = append(in.ToolIDs, in.ToolIDs[0])
		},
	} {
		who := p
		spec := toolSpec()
		in := NewMission{Goal: "Inspect onboarding", LocalModel: DeviceModel, Binding: "offline", Tools: []ToolSpec{spec}, ToolIDs: []string{spec.Digest()}}
		vary(&who, &in)
		if err := s.Write(t.Context(), who, func(tx *Tx) error { _, err := tx.Create(in); return err }); !errors.Is(err, ErrDenied) {
			t.Fatal(err)
		}
	}
	for _, a := range []Action{
		{Kind: "invoke", Tool: "unapproved"},
		{Kind: "invoke", Tool: "activation", Text: "another argument"},
		{Kind: "invoke", Tool: "activation", Path: "arbitrary"},
		{Kind: "fork", Team: []Assignment{{"fake", "tool", "Escalate"}}},
	} {
		p := seed(t, s)
		id := grantTool(t, s, p)
		complete(t, s, toolNext(t, s, p), a, 0)
		d := inspect(t, s, p, id)
		if d.Mission.Tools[0].Task != "" || slices.ContainsFunc(d.Tasks, func(x Task) bool { return x.Role == "tool" }) {
			t.Fatal("granted", a)
		}
	}
}
