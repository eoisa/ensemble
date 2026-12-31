package providers

import (
	"bytes"
	"reflect"
	"slices"
	"testing"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
)

func filePlanJob(t *testing.T) (core.Job, *config.Workspace) {
	t.Helper()
	w := &configs(t).Workspaces[0]
	snap := project.Snapshot{ID: "scope", Name: "Navigation", Brief: "Fix both boundaries.", Files: map[string]string{
		"src/left.js":  "function open(x) {\n  return x < 3;\n}\n",
		"src/right.js": "function close(x) {\n  return x > 5;\n}\n",
	}}
	review := project.ReviewHash(snap, project.CheckInfo{}, nil)
	w.GitHub = &config.GitHub{TrustedCI: true, Snapshot: snap.ID, Files: snap.Paths()}
	w.Sandbox = &config.Sandbox{Snapshot: snap.ID, Function: &config.FunctionPin{Review: review}}
	j := core.Job{Mission: core.Mission{ID: core.ID("mission"), Revision: 1, Mode: core.Connected,
		SourceReview: review, Snapshot: snap.ID, Binding: "scope", Editable: snap.Paths(), Goal: "Make navigation clearer.", Deliverable: "change", AssignFiles: true, Publish: true}, Snapshot: snap}
	j.Task = core.Task{Role: "lead", Attempt: core.ID("attempt"), Grant: core.Grant{Plan: true, Read: true, Delegate: []string{"builder"}}}
	return j, w
}

func TestFilePlanSelection(t *testing.T) {
	j, w := filePlanJob(t)
	r := w.Routes["lead"]
	r.MaxInput = 16000
	var offered core.Action
	body, err := connectedWithPlan(j, w, r, nil, &offered)
	if err != nil || !bytes.Contains(body, []byte("assign_files")) || offered.Kind != "fork" || len(offered.Team) != 2 || offered.Assumption == nil {
		t.Fatal("missing plan", err)
	}
	for i, a := range offered.Team {
		if a.Role != "builder" || offered.Targets[a.Name] != j.Mission.Editable[i] {
			t.Fatal("bad targets", offered)
		}
	}
	accept := core.Outcome{Action: core.Action{Kind: "assign_files"}, Input: 71, Output: 4, Charge: 9}
	expected := accept
	expected.Action = offered
	if !reflect.DeepEqual(expected, resolveAssignment(accept, offered)) {
		t.Fatal("selection changed accounting")
	}
	for _, bad := range []core.Action{
		{Kind: "assign_files", Text: "change plan"}, {Kind: "assign_files", Artifact: "different"},
		{Kind: "assign_files", Targets: map[string]string{"new": "wider"}}, {Kind: "assign_files", Team: offered.Team},
		{Kind: "fork", Team: offered.Team}, {Kind: "test_combination"},
	} {
		o := core.Outcome{Action: bad}
		if !reflect.DeepEqual(o, resolveAssignment(o, offered)) {
			t.Fatal("reinterpreted a different action", bad)
		}
	}
	r.MaxInput = 512
	if raw, err := connectedWithPlan(j, w, r, nil, &offered); err == nil || len(raw) > 0 || offered.Kind != "" || resolveAssignment(accept, offered).Action.Kind == "fork" {
		t.Fatal("stale plan after framing error")
	}
	r.MaxInput = 16000
	w.GitHub.Files = w.GitHub.Files[:1]
	if _, err := connectedWithPlan(j, w, r, nil, &offered); err == nil || offered.Kind != "" {
		t.Fatal("accepted changed operator grant")
	}
}

func TestFilePlanUsesOnlyCompatibleVerdicts(t *testing.T) {
	j, w := filePlanJob(t)
	const left, right = "src/left.js", "src/right.js"
	a := project.Edit{Path: left, Before: "  return x < 3;\n", After: "  return x <= 3;\n"}
	b := project.Edit{Path: right, Before: "  return x > 5;\n", After: "  return x >= 5;\n"}
	add := func(points int, edits ...project.Edit) string {
		candidate, diff, err := j.Snapshot.Apply(edits)
		if err != nil {
			t.Fatal(err)
		}
		patch := core.Artifact{Kind: "patch", ID: core.ID("artifact"), Mission: j.Mission.ID, Revision: 1, Author: core.ID("attempt"), Hash: candidate.Hash(), Base: j.Snapshot.Hash(), Body: diff, Edits: edits}
		proof := core.Artifact{Kind: "verdict", ID: core.ID("artifact"), Mission: patch.Mission, Revision: 1, Author: core.ID("attempt"), Hash: patch.Hash, Base: patch.Base, Verifies: patch.ID, Scores: &core.CheckScores{Baseline: 3, Candidate: points, Total: 10}}
		j.Artifacts = append(j.Artifacts, patch, proof)
		return patch.ID
	}
	aid := add(7, a)
	if o := fileTeamChoice(j); o.Kind != "fork" || len(o.Team) != 1 || o.Targets[o.Team[0].Name] != right {
		t.Fatal("repeated good work", o)
	}
	bid := add(6, b)
	r := w.Routes["lead"]
	r.MaxInput = 22000
	var offer core.Action
	body, err := connectedWithPlan(j, w, r, nil, &offer)
	if err != nil || offer.Kind != "integrate" || !slices.Equal(offer.Parts, []string{aid, bid}) || !bytes.Contains(body, []byte("test_combination")) {
		t.Fatal("missing checked combination", err, offer)
	}
	o := resolveAssignment(core.Outcome{Action: core.Action{Kind: "test_combination"}}, offer)
	if !reflect.DeepEqual(o.Action, offer) {
		t.Fatal("wrong choice")
	}
	for _, a := range []core.Action{{Kind: "test_combination", Parts: []string{bid, aid}}, {Kind: "assign_files"}, {Kind: "integrate"}} {
		resolved := resolveAssignment(core.Outcome{Action: a}, offer)
		if !reflect.DeepEqual(a, resolved.Action) {
			t.Fatal("repaired unapproved selection")
		}
	}
	for i, modify := range []func([]core.Artifact){
		func(a []core.Artifact) { a[0].Revision++ }, func(a []core.Artifact) { a[1].Mission = "different" },
		func(a []core.Artifact) { a[2].Body = "wrong" }, func(a []core.Artifact) { a[3].Base = "foreign" },
		func(a []core.Artifact) { a[3].Author = a[0].Author }, func(a []core.Artifact) { a[0].Author = j.Task.Attempt },
		func(a []core.Artifact) { a[1].Scores = nil }, func(a []core.Artifact) { a[1].Scores = &core.CheckScores{Baseline: 2, Candidate: 3, Total: 10} },
		func(a []core.Artifact) { a[3].Scores = &core.CheckScores{Baseline: 3, Candidate: 2, Total: 10} },
		func(a []core.Artifact) { a[3].Hash = "wrong" }, func(a []core.Artifact) { a[1].Verifies = bid },
	} {
		other := j
		other.Artifacts = slices.Clone(j.Artifacts)
		modify(other.Artifacts)
		if fileTeamChoice(other).Kind == "integrate" {
			t.Fatalf("invalid pair %d", i)
		}
	}
	add(8, a, b)
	if fileTeamChoice(j).Kind == "integrate" {
		t.Fatal("repeated checked assembly")
	}
	b.After = "  return x > 6;\n"
	retry := add(5, b)
	if choice := fileTeamChoice(j); choice.Kind != "integrate" || !slices.Equal(choice.Parts, []string{aid, retry}) {
		t.Fatal("failed to vary one file", choice)
	}
}

func TestFilePlanReturnedComparison(t *testing.T) {
	for _, test := range []struct{ line, want string }{
		{"return items < limit;", "return items <= limit;"},
		{"return limit >= -8;", "return limit > -8;"},
		{"return items <= 17;", "return items < 17;"},
		{"return req.x > 0;", ""}, {"return items > missing;", ""},
		{"return items > 1 && valid;", ""}, {"return 'limit < 8';", ""},
		{"if (!valid) return false;", ""},
	} {
		src := "function eligible(items, limit, valid) {\n  " + test.line + "\n}\n"
		choice := statement{Line: 2, Before: "  " + test.line + "\n", Path: "src/check.js"}
		if got := choice.scopedCondition(src, nil, true); got != test.want {
			t.Fatal(test.line, got)
		}
		if test.want != "" && choice.conditionOption(src, nil) != "" {
			t.Fatal("changed legacy options")
		}
	}
}
