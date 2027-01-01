package providers

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
)

func jointJob(t *testing.T) core.Job {
	t.Helper()
	var source project.Submission
	raw, err := os.ReadFile("../../examples/return.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &source); err != nil {
		t.Fatal(err)
	}
	c, err := source.Checks.Inspect(source.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	j := deviceJob()
	j.Snapshot = source.Snapshot
	j.Mission.Snapshot = "src_joint"
	j.Snapshot.ID = j.Mission.Snapshot
	j.Mission.Checks = &c
	j.Mission.Editable = []string{c.Path, source.Checks.Helpers[0].Path}
	j.Mission.Helpers = source.Checks.Helpers
	j.Children = []core.Task{{Role: "analyst", State: "accepted"}}
	j.Task = core.Task{Role: "lead", Turn: 1, Depth: 1, Grant: core.Grant{Read: true, Plan: true, Delegate: []string{"builder"}}}
	return j
}

func TestHandoffSelection(t *testing.T) {
	j := jointJob(t)
	resolve := func(n int) core.Outcome {
		t.Helper()
		body, opts, err := devicePrompt(j)
		if err != nil || !strings.Contains(string(body), "nextSteps") {
			t.Fatal("missing handoffs", err)
		}
		response := deviceReply{ID: "receipt", Model: core.DeviceModel, Usage: deviceUsage{Input: 30, Output: 25}, Choices: []deviceChoice{{Reason: "stop"}}}
		response.Choices[0].Message.Content = fmt.Sprintf(`{"kind":"coordinate","option":%d,"text":"Pair changes."}`, n)
		return deviceResult(j, response, opts)
	}
	if resolve(0).Failure == "" || resolve(4).Failure == "" {
		t.Fatal("out-of-range handoff")
	}
	a := resolve(1).Action
	if a.Kind != "fork" || len(a.Team) != 2 || len(a.Targets) != 2 || a.Targets["Repair currentInvitation"] != "src/invitation.js" || a.Targets["Repair destination"] != "src/destination.js" {
		t.Fatal(a)
	}
	add := func(id string, score int, edits ...project.Edit) {
		t.Helper()
		updated, body, err := j.Snapshot.Apply(edits)
		if err != nil {
			t.Fatal(err)
		}
		j.Artifacts = append(j.Artifacts, core.Artifact{Kind: "patch", ID: id, Body: body, Edits: edits, Hash: updated.Hash()},
			core.Artifact{Kind: "verdict", ID: id + "_result", Verifies: id, Hash: updated.Hash(), Scores: &core.CheckScores{Baseline: 23, Candidate: score, Total: 48}, Passed: score == 48})
	}
	better := project.Edit{Path: "src/invitation.js", Before: "  return ageMinutes <= 30;\n", After: "  return ageMinutes < 30;\n"}
	unchanged := project.Edit{Path: "src/destination.js", Before: "  return \"home\";\n", After: "  return 'home';\n"}
	worse := unchanged
	worse.After = "  return 'denied';\n"
	good := project.Edit{Path: "src/destination.js", Before: "  if (!member && !consent) return \"denied\";\n", After: "  if (!member || !consent) return \"denied\";\n"}
	add("early", 24, better)
	add("weak", 21, worse)
	if a := resolve(1).Action; a.Kind != "fork" || len(a.Team) != 1 || a.Targets[a.Team[0].Name] != good.Path {
		t.Fatal("replaced better fix", a)
	}
	add("neutral", 23, unchanged)
	if a := resolve(1).Action; a.Kind != "integrate" || !slices.Equal(a.Parts, []string{"early", "neutral"}) {
		t.Fatal("lost neutral candidate", a)
	}
	add("neutralPair", 24, unchanged, better)
	if a := resolve(1).Action; a.Kind != "fork" || len(a.Team) != 1 || a.Targets[a.Team[0].Name] != good.Path {
		t.Fatal("did not target the stalled file", a)
	}
	add("latest", 47, good)
	if a := resolve(1).Action; a.Kind != "integrate" || !slices.Equal(a.Parts, []string{"early", "latest"}) {
		t.Fatal("reused old proposal", a)
	}
	add("pair", 48, good, better)
	if len(handoffs(j)) != 0 {
		t.Fatal("more work after success")
	}
	for _, change := range []func(*core.Job){
		func(j *core.Job) { j.Mission.Publish = true }, func(j *core.Job) { j.Mission.Mode = core.Connected },
		func(j *core.Job) { j.Task.Grant.Plan = false }, func(j *core.Job) { j.Task.Grant.Delegate = nil }, func(j *core.Job) { j.Mission.Editable = nil },
	} {
		c := jointJob(t)
		change(&c)
		if _, ok := handoffAction(c, 1, "unauthorized"); ok {
			t.Fatal("invalid handoff")
		}
	}
}

func TestAssignedBuilder(t *testing.T) {
	j := jointJob(t)
	j.Task = core.Task{Role: "builder", Grant: core.Grant{Read: true, Edit: true, Target: "src/invitation.js"}}
	j.Artifacts = []core.Artifact{
		{ID: "other", Kind: "patch", Body: "irrelevant-change", Edits: []project.Edit{{Path: "src/destination.js"}}},
		{Kind: "verdict", Verifies: "other", Passed: true, Body: "unrelated-proof"},
	}
	body, opts, err := devicePrompt(j)
	if err != nil || strings.Contains(string(body), "irrelevant-change") || strings.Contains(string(body), "unrelated-proof") || !allowedAction(opts, `{"kind":"read","path":"src/invitation.js"}`) || allowedAction(opts, `{"kind":"read","path":"src/destination.js"}`) {
		t.Fatal("builder scope", err)
	}
	if len(j.Artifacts) != 2 || j.Artifacts[0].ID != "other" || j.Mission.Checks.Path != "src/destination.js" {
		t.Fatal("mutated the sealed job")
	}
	j.Task.Grant.Target = ""
	if _, _, err := devicePrompt(j); err == nil {
		t.Fatal("unassigned file")
	}
}

func TestRepairExpressionsStayBounded(t *testing.T) {
	args := []string{"a", "b", "flag", "n"}
	f := []project.FunctionTarget{{Path: "helper.js", Function: "seats"}}
	for _, tc := range [][2]string{
		{"if (seats(a, b) > n) return 'full';", "if (seats(a, b) >= n) return 'full';"},
		{"return a<=30;", "return a<30;"},
		{"return b > n;", "return b >= n;"},
		{"return other>n;", ""},
		{"if (external(a) > n) return 'full';", ""},
		{"if (seats(a, f()) > n) return 'full';", ""},
		{"if (seats(x) > n) return 'full';", ""},
		{"if (seats(a + b) > n) return 'full';", ""},
		{"if (seats(a) > n && flag) return 'full';", ""},
	} {
		if got := compareOption(tc[0], args, f); got != tc[1] {
			t.Fatal(tc[0], got)
		}
	}
	labels := statusChoices("if (flag) return 'home';", args, `Use "halted" or 'waiting', never 'home'. "halted" "invalid;()" "a/b"`)
	if !slices.Equal(labels, []string{"if (flag) return 'halted';", "if (flag) return 'waiting';"}) {
		t.Fatal(labels)
	}
	if len(statusChoices("if (other) return 'home';", args, `'away'`)) != 0 || len(statusChoices("if (flag) return 'home';", args, strings.Repeat("x", 1801)+`'omitted'`)) != 0 {
		t.Fatal("unbound literal")
	}
}

func TestPairedHandoffs(t *testing.T) {
	j := jointJob(t)
	c := j.Mission.Checks
	path := c.Path
	c.PairStatements = true
	j.Mission.Helpers = nil
	j.Mission.Editable = []string{path}
	a := project.Edit{Path: path, Before: "  if (!verified && !accepted) return \"review\";\n", After: "  if (!verified || !accepted) return \"review\";\n"}
	b := project.Edit{Path: path, Before: "  if (taken > limit) return \"wait\";\n", After: "  if (taken >= limit) return \"wait\";\n"}
	j.Snapshot.Files = map[string]string{path: "function destination(verified, accepted, taken, limit) {\n" + a.Before + b.Before + "  return \"start\";\n}\n"}
	j.Snapshot.Brief = "Keep all onboarding conditions."
	plan := func(kind string) {
		t.Helper()
		steps := handoffs(j)
		if kind == "" {
			if len(steps) != 0 {
				t.Fatal("unexpected options", steps)
			}
			return
		}
		prompt, _, err := devicePrompt(j)
		if err != nil || !strings.Contains(string(prompt), "nextSteps") {
			t.Fatal("planner lost handoff", err)
		}
		action, ok := handoffAction(j, 1, "Both conditions affect admission.")
		if !ok || action.Kind != kind || len(steps) != 1 || len(action.Targets) != 0 || len(action.Edits) != 0 {
			t.Fatal("invalid option", steps, action)
		}
		if _, ok := handoffAction(j, 2, "Unsupported"); ok {
			t.Fatal("out of range option")
		}
		if kind == "integrate" && !slices.Equal(action.Parts, []string{"first", "second"}) {
			t.Fatal("wrong candidates", action)
		}
	}
	add := func(id string, score int, e project.Edit) {
		next, diff, err := j.Snapshot.Apply([]project.Edit{e})
		if err != nil {
			t.Fatal(err)
		}
		j.Artifacts = append(j.Artifacts, core.Artifact{Kind: "patch", ID: id, Body: diff, Hash: next.Hash(), Base: j.Snapshot.Hash(), Edits: []project.Edit{e}}, core.Artifact{Kind: "verdict", ID: id + "_result", Verifies: id, Hash: next.Hash(), Base: j.Snapshot.Hash(), Scores: &core.CheckScores{Baseline: 20, Candidate: score, Total: 48}})
	}
	plan("fork")
	add("first", 44, a)
	plan("fork")
	builder := j
	builder.Task = core.Task{Role: "builder", Grant: core.Grant{Read: true, Edit: true}}
	if len(repairOptions(builder)) != 0 {
		t.Fatal("unread file")
	}
	supplyRead(&builder, path, j.Snapshot.Files[path])
	options := repairOptions(builder)
	if len(options) != 1 || options[0].Line != 3 {
		t.Fatal("untested alternatives", options)
	}
	add("second", 24, b)
	plan("integrate")
	t.Run("past assignments do not displace an authorized trial", func(t *testing.T) {
		trial := j
		trial.Mission.ID, trial.Mission.Revision = "mission_focus", 2
		trial.Task.Turn = 4
		trial.Task.Grant.Forum = true
		trial.Task.History = []string{"Delegate the first repair", "Ask again about capacity", "Ask again about capacity", "Different author", "Earlier revision", "Unmatched observation"}
		for i, line := range trial.Task.History[:5] {
			msg := core.Message{Mission: trial.Mission.ID, Author: "lead", Kind: "plan", Revision: 2, Text: line}
			if i == 3 {
				msg.Author = "researcher"
			}
			if i == 4 {
				msg.Revision--
			}
			trial.Messages = append(trial.Messages, msg)
		}
		trial.Posts = []core.Post{{ID: "post_concern", Intent: "finding", Text: "Product observation"}}
		render := func(j core.Job) (string, []schema) {
			t.Helper()
			body, menu, err := devicePrompt(j)
			if err != nil {
				t.Fatal(err)
			}
			var request struct{ Messages []struct{ Content string } }
			if err := json.Unmarshal(body, &request); err != nil || len(request.Messages) != 2 {
				t.Fatal("invalid request", err)
			}
			return request.Messages[1].Content, menu
		}
		text, menu := render(trial)
		for _, required := range []string{`"completedPlansOmitted":3`, "Different author", "Earlier revision", "Unmatched observation", "Product observation", "first", "second", "44/48", "24/48"} {
			if !strings.Contains(text, required) {
				t.Error("lost context", required)
			}
		}
		if strings.Contains(text, "Delegate the first repair") || strings.Contains(text, "Ask again about capacity") {
			t.Error("repeating completed assignments")
		}
		for _, legal := range []string{
			`{"kind":"coordinate","option":1,"text":"Test the pair."}`,
			`{"kind":"block","category":"safety","text":"A safety concern."}`,
			`{"kind":"alert","category":"suppression","post":"post_concern"}`,
		} {
			if !allowedAction(menu, legal) {
				t.Error("lost escape or handoff", legal)
			}
		}
		trial.Artifacts = trial.Artifacts[:2]
		if s, _ := render(trial); !strings.Contains(s, "Ask again about capacity") || strings.Contains(s, "completedPlansOmitted") {
			t.Error("condensed history before a trial existed")
		}
	})
	j.Artifacts[3].Hash = "wrong"
	plan("fork")
	j.Artifacts[3].Hash = j.Artifacts[2].Hash
	c.PairStatements = false
	plan("")
	c.PairStatements = true
	j.Mission.Publish = true
	plan("")
	j.Mission.Publish = false
	combined, ok := c.Pair(j.Snapshot, a, b)
	if !ok {
		t.Fatal("pair")
	}
	add("tested", 26, combined)
	j.Artifacts[4].Parts = []core.Component{{Patch: "first"}, {Patch: "second"}}
	plan("fork")
	j.Artifacts[5].Passed = true
	plan("")
}

func TestRedirectAfterJointLossOfHelper(t *testing.T) {
	j := jointJob(t)
	j.Mission.ID = "mission"
	j.Mission.Revision = 2
	path := j.Mission.Checks.Path
	helper := j.Mission.Helpers[0].Path
	base := j.Snapshot.Hash()
	add := func(id string, score int, edits ...project.Edit) {
		t.Helper()
		next, body, err := j.Snapshot.Apply(edits)
		if err != nil {
			t.Fatal(err)
		}
		j.Artifacts = append(j.Artifacts,
			core.Artifact{ID: id, Kind: "patch", Mission: "mission", Revision: 2, Author: "builder", Base: base, Hash: next.Hash(), Body: body, Edits: edits},
			core.Artifact{ID: "verified-" + id, Kind: "verdict", Mission: "mission", Revision: 2, Author: "checker", Base: base, Hash: next.Hash(), Verifies: id, Scores: &core.CheckScores{Baseline: 23, Candidate: score, Total: 48}, Passed: score == 48})
	}
	helperEdit := project.Edit{Path: helper, Before: "  return ageMinutes <= 30;\n", After: "  return ageMinutes < 30;\n"}
	wrong := project.Edit{Path: path, Before: "  if (currentInvitation(ageMinutes, invited)) return \"workspace\";\n", After: "  if (!member || !consent) return \"denied\";\n"}
	correct := project.Edit{Path: path, Before: "  if (!member && !consent) return \"denied\";\n", After: wrong.After}
	add("expiry", 24, helperEdit)
	add("misplaced", 45, wrong)
	if got := handoffs(j); len(got) != 1 || got[0].action.Kind != "integrate" {
		t.Fatal("skipped original joint test", got)
	}
	add("combined", 45, helperEdit, wrong)
	choices := handoffs(j)
	if len(choices) != 1 || choices[0].action.Kind != "fork" || !slices.Equal(choices[0].Files, []string{path}) {
		t.Fatal("retried the unused helper", choices)
	}
	if call := RemovedDirectCall(j.Snapshot, path, j.Mission.Helpers, wrong); call != "currentInvitation" {
		t.Fatal("wrong helper reported", call)
	}
	if RemovedDirectCall(j.Snapshot, path, nil, wrong) != "" || RemovedDirectCall(j.Snapshot, helper, j.Mission.Helpers, wrong) != "" {
		t.Fatal("reported a call outside the helper list or wrong target")
	}
	// Route on a missing direct call only. A second possible reference,
	// another target or an undeclared name is not enough.
	other := j
	other.Snapshot.Files = map[string]string{path: j.Snapshot.Files[path] + "// currentInvitation\n"}
	if removedHelper(other, wrong) || removedHelper(j, correct) || removedHelper(j, helperEdit) {
		t.Fatal("spurious dependency")
	}
	untouched := wrong
	untouched.After = "  return currentInvitation(ageMinutes, invited);\n"
	if removedHelper(j, untouched) {
		t.Fatal("call is still present")
	}
	local := j
	local.Task = core.Task{Role: "builder", Grant: core.Grant{Read: true, Edit: true, Target: path}}
	local, ok := builderView(local)
	if !ok || len(repairOptions(local)) != 0 {
		t.Fatal("unread repair")
	}
	supplyRead(&local, path, j.Snapshot.Files[path])
	options := repairOptions(local)
	if len(options) != 1 || options[0].Line != 2 || options[0].Replacement != strings.TrimSpace(correct.After) {
		t.Fatal("missing caller repair", options)
	}
	if body, _, err := devicePrompt(local); err != nil || !strings.Contains(string(body), "repairOptions") {
		t.Fatal("no offered choice", err)
	}
	for _, change := range []func(*core.Job){
		func(v *core.Job) { v.Task.Grant.Edit = false }, func(v *core.Job) { v.Task.Grant.Read = false },
		func(v *core.Job) { v.Task.Grant.Target = helper }, func(v *core.Job) { v.Mission.Revision++ },
		func(v *core.Job) { v.Artifacts[1].Author = "builder" }, func(v *core.Job) { v.Artifacts[1].Hash = "different" },
		func(v *core.Job) { v.Task.History = nil }, func(v *core.Job) { v.Mission.Publish = true },
	} {
		v := local
		v.Artifacts = slices.Clone(local.Artifacts)
		change(&v)
		if len(repairOptions(v)) > 0 {
			t.Fatal("unverified alternative")
		}
	}

	// Recreate a pre-fix lead also dispatching the helper again. Both
	// simple alternate guards have been tried and independently rejected.
	reversed := project.Edit{Path: helper, Before: "  if (!invited) return false;\n", After: "  if (invited) return false;\n"}
	add("reversed", 17, reversed)
	stopped := j
	stopped.Task = core.Task{Role: "builder", Parent: "lead", Grant: core.Grant{Read: true, Edit: true, Target: helper}}
	supplyRead(&stopped, helper, j.Snapshot.Files[helper])
	const duplicate = "Action rejected: invalid request: that candidate already exists. Review the earlier verdict and propose another change"
	stopped.Task.Failures = 2
	stopped.Task.Turn = 3
	stopped.Task.History = append(stopped.Task.History, duplicate, duplicate)
	scoped, ok := builderView(stopped)
	if !ok || !returnToLead(scoped) || len(repairOptions(scoped)) > 0 {
		t.Fatal("expected an exhausted file owner")
	}
	_, menu, err := devicePrompt(stopped)
	if err != nil || !allowedAction(menu, `{"kind":"report","text":"Earlier attempts at this file have already been checked."}`) || allowedAction(menu, `{"kind":"patch","text":"Again","path":"src/invitation.js","line":2,"replacement":"if (invited) return false;"}`) {
		t.Fatal("no way to return evidence", err)
	}
	for _, change := range []func(*core.Job){
		func(v *core.Job) { v.Task.Parent = "" }, func(v *core.Job) { v.Task.Grant.Read = false },
		func(v *core.Job) { v.Task.Failures = 1 }, func(v *core.Job) { v.Task.History[2] = "Action rejected: unauthorized" },
		func(v *core.Job) { v.Task.History[1] = "A duplicate was found." }, func(v *core.Job) { v.Artifacts = nil },
		func(v *core.Job) { v.Task.Enables = []string{"other"} }, func(v *core.Job) { v.Mission.RequireCheck = true },
		func(v *core.Job) { v.Mission.Revision++ }, func(v *core.Job) { v.Task.Grant.Target = "" }, func(v *core.Job) { v.Mission.Publish = true },
	} {
		v := scoped
		v.Task.History = slices.Clone(scoped.Task.History)
		change(&v)
		if returnToLead(v) {
			t.Fatal("permitted unsupported handoff")
		}
	}

	// A service-observed exit releases a file assignment, but does not
	// carry across revisions or prohibit testing existing components.
	exhausted := j
	exhausted.Task.ID = "lead"
	child := stopped.Task
	child.Mission, child.Revision, child.State, child.DuplicateExit = "mission", 2, "accepted", true
	exhausted.Children = append(slices.Clone(exhausted.Children), child)
	if got := handoffs(exhausted); len(got) != 1 || !slices.Equal(got[0].Files, []string{path}) {
		t.Fatal(got)
	}
	child.Grant.Target = path
	child.Revision = 1
	exhausted.Children = append(exhausted.Children, child)
	if len(handoffs(exhausted)) != 1 {
		t.Fatal("old exit blocked a new revision")
	}
	exhausted.Children[len(exhausted.Children)-1].Revision = 2
	if len(handoffs(exhausted)) != 0 {
		t.Fatal("cycled through exhausted builders")
	}
	_, blocked, err := devicePrompt(exhausted)
	if err != nil || !allowedAction(blocked, `{"kind":"block","category":"outside_scope","text":"Distinct proposals exhausted."}`) {
		t.Fatal(err)
	}
	if os.Getenv("ISA_REDIRECT_LIVE") == "yes" {
		checkRedirectModel(t, j, local, stopped, reversed, helperEdit, wrong, correct)
	}
	add("correct", 47, correct)
	exhausted.Artifacts = j.Artifacts
	if got := handoffs(exhausted); len(got) != 1 || got[0].action.Kind != "integrate" {
		t.Fatal("blocked a new joint test", got)
	}
	if got := handoffs(j); len(got) != 1 || !slices.Equal(got[0].Patches, []string{"expiry", "correct"}) {
		t.Fatal("lost the good helper", got)
	}
	add("shippable", 48, helperEdit, correct)
	if len(handoffs(j)) != 0 {
		t.Fatal("continued after passing")
	}
}

func fourFiles(t *testing.T) core.Job {
	t.Helper()
	j := jointJob(t)
	j.Mission.ID, j.Mission.Revision = "mission", 2
	j.Task.ID = "lead"
	for _, name := range []string{"tier", "active"} {
		f := project.FunctionTarget{Path: "src/" + name + ".js", Function: name}
		j.Snapshot.Files[f.Path] = "function " + name + "(n) {\n  return n > 0;\n}\n"
		j.Mission.Helpers = append(j.Mission.Helpers, f)
		j.Mission.Editable = append(j.Mission.Editable, f.Path)
	}
	return j
}

func TestReadBeforeReview(t *testing.T) {
	j := fourFiles(t)
	path := j.Mission.Helpers[1].Path
	j.Task = core.Task{ID: "builder", Parent: "lead", Role: "builder", Grant: core.Grant{Read: true, Edit: true, Target: path}}
	report := `{"kind":"report","text":"This helper already tests the positive range."}`
	check := func(want bool) {
		t.Helper()
		_, options, err := devicePrompt(j)
		if err != nil || allowedAction(options, report) != want || allowedAction(options, `{"kind":"deliver","text":"done"}`) {
			t.Fatalf("want finding=%t, err=%v, actions=%v", want, err, options)
		}
	}
	check(false)
	supplyRead(&j, path, j.Snapshot.Files[path])
	check(true)
	assigned, ok := builderView(j)
	if !ok || !fileReview(assigned) || assigned.Mission.Checks.Count != j.Mission.Checks.Count {
		t.Fatal("lost original check")
	}
	for i, change := range []func(*core.Job){
		func(x *core.Job) { x.Task.Parent = "" },
		func(x *core.Job) { x.Task.Grant.Read = false },
		func(x *core.Job) { x.Task.Grant.Edit = false },
		func(x *core.Job) { x.Task.Grant.Target = j.Mission.Checks.Path },
		func(x *core.Job) { x.Task.Reads = nil },
		func(x *core.Job) { x.Task.Enables = []string{"next"} },
		func(x *core.Job) { x.Mission.Publish = true },
		func(x *core.Job) { x.Mission.Helpers = x.Mission.Helpers[:2] },
		func(x *core.Job) { x.Mission.RequireCheck = true },
		func(x *core.Job) { x.Mission.LocalModel = "" },
		func(x *core.Job) { x.Mission.Mode = core.Connected },
	} {
		other := assigned
		change(&other)
		if fileReview(other) {
			t.Fatalf("unqualified review %d", i)
		}
	}
	j.Task.Enables = []string{"next"}
	check(false)
}

func TestRevisitAfterOthers(t *testing.T) {
	j := fourFiles(t)
	f := j.Mission.Helpers[0]
	j.Children = append(j.Children, core.Task{Role: "builder", ID: "child", Mission: j.Mission.ID, Parent: j.Task.ID, State: "accepted", Revision: 2, Grant: core.Grant{Target: f.Path}})
	a := core.Artifact{ID: "record", Task: "child", Kind: "finding", Mission: j.Mission.ID, Revision: 2}
	j.Artifacts = []core.Artifact{a}
	steps := handoffs(j)
	if len(steps) != 4 || len(steps[0].Files) != 3 {
		t.Fatalf("wanted three remaining targets: %v", steps)
	}
	for _, h := range steps {
		if h.action.Kind != "fork" || slices.Contains(h.Files, f.Path) {
			t.Fatal("retried too soon", h)
		}
	}
	single := []project.FunctionTarget{f}
	if !slices.Equal(preferUnreviewed(j, single), single) {
		t.Fatal("permanently exempted a file")
	}
	for _, change := range []func(*core.Artifact){
		func(r *core.Artifact) { r.Kind = "patch" },
		func(r *core.Artifact) { r.Task = "elsewhere" },
		func(r *core.Artifact) { r.Mission = "other" },
		func(r *core.Artifact) { r.Revision-- },
	} {
		j.Artifacts[0] = a
		change(&j.Artifacts[0])
		if next := handoffs(j); len(next) == 0 || len(next[0].Files) != 4 {
			t.Fatal("unrelated report had an effect")
		}
	}
}

func TestInitialReviewMenu(t *testing.T) {
	j := fourFiles(t)
	path := j.Mission.Helpers[1].Path
	j.Task = core.Task{ID: "builder", Parent: "lead", Role: "builder", Grant: core.Grant{Read: true, Edit: true, Target: path}}
	j.Task.Provider = "local/" + core.DeviceModel
	if sub, ok := builderView(j); !ok || len(repairOptions(sub)) > 0 {
		t.Fatal("option before read")
	}
	supplyRead(&j, path, j.Snapshot.Files[path])
	body, opts, err := devicePrompt(j)
	if err != nil {
		t.Fatal(err)
	}
	want := "return n >= 0;"
	var got []core.RepairInput
	if !approveBody(j, body, func(r *core.ModelRequest) error {
		got = r.Repairs
		if len(r.Files) != 1 || r.Files[0].Bytes < len(want) {
			t.Fatal("source missing from request")
		}
		return nil
	}) || len(got) != 1 || got[0].Path != path || got[0].Line != 2 || got[0].Bytes != len(want) || got[0].Digest != core.Digest([]byte(want)) {
		t.Fatal("repair receipt", got)
	}
	answer := func(raw string) core.Outcome {
		result := deviceReply{ID: "receipt", Model: core.DeviceModel, Usage: deviceUsage{Input: 30, Output: 25}, Choices: []deviceChoice{{Reason: "stop"}}}
		result.Choices[0].Message.Content = raw
		return deviceResult(j, result, opts)
	}
	if v := answer(`{"kind":"try","option":1,"text":"Include equality here."}`); v.Failure != "" || v.Action.Kind != "patch" || len(v.Action.Edits) != 1 || v.Action.Edits[0].Path != path || strings.TrimSpace(v.Action.Edits[0].After) != want {
		t.Fatal(v)
	}
	if v := answer(`{"kind":"try","option":2,"text":"Invented."}`); v.Failure == "" {
		t.Fatal("invented choice")
	}
	if v := answer(`{"kind":"report","text":"Positive excludes zero, as specified."}`); v.Failure != "" || v.Action.Kind != "report" || len(v.Action.Edits) > 0 {
		t.Fatal(v)
	}
	if v := answer(fmt.Sprintf(`{"kind":"patch","path":%q,"line":2,"replacement":"return n > 3;","text":"Explicit proposal."}`, path)); v.Failure != "" || v.Action.Kind != "patch" {
		t.Fatal(v)
	}
	j.Task.Enables = []string{"next"}
	if sub, ok := builderView(j); !ok || len(repairOptions(sub)) > 0 {
		t.Fatal("menu on prerequisite")
	}
}

func TestSmallerAssemblyRequiresNewTests(t *testing.T) {
	j := jointJob(t)
	var paths, ids []string
	var changes []project.Edit
	gains := map[string]int{}
	for i, score := range []int{8, 0, 9, 0} {
		path := fmt.Sprintf("src/part%d.js", i)
		j.Snapshot.Files[path] = "function allowed(n) {\n  return n > 0;\n}\n"
		paths = append(paths, path)
		ids = append(ids, fmt.Sprintf("candidate_%d", i))
		changes = append(changes, project.Edit{Path: path, Before: "  return n > 0;\n", After: "  return n >= 0;\n"})
		gains[path] = score
	}
	known := map[string]bool{}
	for _, indices := range [][]int{{0, 2}, {0, 1, 2}, {0, 2, 3}} {
		h, ok := smallerAssembly(j, paths, ids, changes, gains, known)
		var want []string
		var attempt []project.Edit
		for _, i := range indices {
			want = append(want, ids[i])
			attempt = append(attempt, changes[i])
		}
		if !ok || h.action.Kind != "integrate" || !slices.Equal(h.action.Parts, want) || !slices.Equal(h.Patches, want) {
			t.Fatal("wanted a separate independent check", want, h)
		}
		next, _, err := j.Snapshot.Apply(attempt)
		if err != nil {
			t.Fatal(err)
		}
		known[next.Hash()] = true
	}
	if _, ok := smallerAssembly(j, paths, ids, changes, gains, known); ok {
		t.Fatal("did not return to full combination")
	}
	if h, ok := smallerAssembly(j, paths[:3], ids[:3], changes[:3], gains, nil); !ok || !slices.Equal(h.Patches, []string{ids[0], ids[2]}) {
		t.Fatal("missing fourth proposal should not include a neutral edit", h)
	}
	if _, ok := smallerAssembly(j, paths[:3], ids[:3], changes[:3], gains, known); ok {
		t.Fatal("repeated a smaller proposal")
	}
	if _, ok := smallerAssembly(j, paths[:2], ids[:2], changes[:2], gains, nil); ok {
		t.Fatal("not enough tested components")
	}
	for _, bad := range []int{0, -1} {
		gains[paths[0]] = bad
		if _, ok := smallerAssembly(j, paths, ids, changes, gains, nil); ok {
			t.Fatal("ineligible assembly", bad)
		}
	}
}

func TestThirdAttemptRequestsFinding(t *testing.T) {
	j := fourFiles(t)
	path := j.Mission.Helpers[1].Path
	j.Task = core.Task{ID: "builder", Parent: "lead", Role: "builder", Grant: core.Grant{Read: true, Edit: true, Target: path}}
	supplyRead(&j, path, j.Snapshot.Files[path])
	const report = `{"kind":"report","text":"I read the cutoff and could not confirm the intended boundary at zero."}`
	const patch = `{"kind":"try","option":1,"text":"Try zero"}`
	for _, fails := range []int{1, 2} {
		j.Task.Failures = fails
		body, menu, err := devicePrompt(j)
		if err != nil || allowedAction(menu, patch) != (fails == 1) || fails == 2 && !allowedAction(menu, report) {
			t.Fatalf("failures=%d err=%v menu=%v", fails, err, menu)
		}
		if fails == 2 && (strings.Contains(string(body), "repairOptions") || allowedAction(menu, `{"kind":"deliver","text":"ready"}`)) {
			t.Fatal("gave an edit menu or delivery to a stalled builder")
		}
	}
	j.Task.Enables = []string{"dependent"}
	_, menu, err := devicePrompt(j)
	if err != nil || allowedAction(menu, report) {
		t.Fatalf("reported instead of satisfying a prerequisite: %v %v", menu, err)
	}
}

func TestNoReassignmentWithoutProgress(t *testing.T) {
	j := fourFiles(t)
	target := j.Mission.Helpers[1].Path
	child := core.Task{ID: "builder", Parent: j.Task.ID, Role: "builder", Mission: j.Mission.ID, Revision: j.Mission.Revision,
		Grant: core.Grant{Target: target, Read: true, Edit: true}, State: "accepted", Failures: 2}
	finding := core.Artifact{ID: "finding", Task: child.ID, Kind: "finding", Mission: j.Mission.ID, Revision: j.Mission.Revision}
	j.Children = []core.Task{child}
	j.Artifacts = []core.Artifact{finding}
	if !exhaustedTargets(j)[target] {
		t.Fatal("missing terminal record")
	}
	if len(handoffs(j)) == 0 {
		t.Fatal("lost unrelated handoffs")
	}
	for _, step := range handoffs(j) {
		if slices.Contains(step.Files, target) {
			t.Fatalf("assigned same file again: %v", step)
		}
	}
	for i, change := range []func(*core.Job){
		func(k *core.Job) { k.Task.ID = "other" },
		func(k *core.Job) { k.Mission.Revision++ },
		func(k *core.Job) { k.Mission.Publish = true },
		func(k *core.Job) { k.Mission.RequireCheck = true },
		func(k *core.Job) { k.Mission.Mode = core.Connected },
		func(k *core.Job) { k.Mission.Helpers = k.Mission.Helpers[:2] },
		func(k *core.Job) { k.Artifacts = nil },
		func(k *core.Job) { k.Artifacts[0].Task = "other" },
		func(k *core.Job) { k.Artifacts[0].Kind = "patch" },
		func(k *core.Job) { k.Artifacts[0].Mission = "other" },
		func(k *core.Job) { k.Artifacts[0].Revision++ },
		func(k *core.Job) { k.Children[0].Failures = 1 },
		func(k *core.Job) { k.Children[0].Enables = []string{"other"} },
		func(k *core.Job) { k.Children[0].Parent = "other" },
		func(k *core.Job) { k.Children[0].State = "ready" },
		func(k *core.Job) { k.Children[0].Role = "researcher" },
		func(k *core.Job) { k.Children[0].Grant.Read = false },
		func(k *core.Job) { k.Children[0].Grant.Edit = false },
	} {
		next := j
		next.Children = []core.Task{child}
		next.Artifacts = []core.Artifact{finding}
		change(&next)
		if len(exhaustedTargets(next)) > 0 {
			t.Fatalf("misclassified assignment %d", i)
		}
	}
}
