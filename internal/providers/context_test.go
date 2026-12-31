package providers

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
)

type framedTurn struct {
	AssignmentAction                   *core.Action
	Statements                         []statement
	ReportAction                       *core.Action
	ReadAction                         *core.Action
	DeliveryAction                     *core.Action
	IntegrationChoices                 []core.Action
	Prerequisites                      []core.Prerequisite
	PrerequisiteCount                  int
	Objective, Assignment, Role, Brief string
	Permissions                        core.Grant
	Files, Editable, History           []string
	Evidence                           []core.Artifact
	Forum                              []core.Post
	Children                           []core.Task
}

func unpack(t *testing.T, b []byte, r config.Route) framedTurn {
	t.Helper()
	if len(b)+framingAllowance > r.MaxInput {
		t.Fatalf("request %d over limit %d", len(b), r.MaxInput)
	}
	var v struct {
		Input    string
		Messages []struct{ Content string }
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	raw := v.Input
	if r.Provider == "anthropic" {
		if len(v.Messages) != 1 {
			t.Fatal("missing messages")
		}
		raw = v.Messages[0].Content
	}
	var f framedTurn
	if err := json.Unmarshal([]byte(raw), &f); err != nil {
		t.Fatal(err)
	}
	return f
}
func largeJob() core.Job {
	m := core.Mission{ID: "first", Revision: 1, Mode: core.Connected, Goal: "Improve the invitation flow.", Budget: 50_000, Deliverable: "change", Forum: true, Roles: []string{"lead", "builder", "analyst"}}
	s := project.Snapshot{ID: "source", Name: "large fixture", Files: map[string]string{}, Brief: strings.Repeat("recommendations <&>・", 2400)}
	for i := range 500 {
		s.Files[fmt.Sprintf("src/%03d-%s.ts", i, strings.Repeat("ui", 48))] = "test"
	}
	x := core.Task{Role: "lead", Name: "Lead", Goal: m.Goal, Grant: core.Grant{Plan: true, Forum: true, Read: true, Delegate: []string{"coordinator", "analyst", "builder", "researcher"}}, Turn: 12}
	j := core.Job{Mission: m, Task: x, Snapshot: s}
	for i := range 32 {
		j.Artifacts = append(j.Artifacts, core.Artifact{ID: fmt.Sprintf("artifact_%d", i), Kind: "finding", Body: strings.Repeat("peer suggestion ", 450)})
		j.Posts = append(j.Posts, core.Post{ID: fmt.Sprintf("post_%d", i), Text: strings.Repeat("team post ", 200)})
		j.Children = append(j.Children, core.Task{Name: fmt.Sprintf("worker %d", i), Output: strings.Repeat("observation ", 350)})
	}
	j.Artifacts[3] = core.Artifact{ID: "trusted", Kind: "verdict", Passed: true, Verifies: "pass", Body: "Check passed"}
	j.Artifacts[4] = core.Artifact{ID: "failed", Kind: "verdict", Passed: false, Verifies: "fail", Body: "Check failed"}
	j.Posts[31].Held = true
	j.Posts[31].Text = "withheld post"
	return j
}
func TestBoundedConnectedInput(t *testing.T) {
	w := &configs(t).Workspaces[0]
	w.Sandbox = &config.Sandbox{Snapshot: "source"}
	j := largeJob()
	if err := j.Snapshot.Validate(); err != nil {
		t.Fatal(err)
	}
	original := slices.Clone(j.Task.Grant.Delegate)
	body := strings.Repeat("π👥\n<>&\t\"x\\", 400)
	path := j.Snapshot.Paths()[499]
	j.Snapshot.Files[path] = body
	j.Task.Reads = []core.ReadResult{{ReadReceipt: core.ReadReceipt{Turn: 12, Kind: "read", Path: path, Size: len(body), Bytes: len(body), Digest: core.Digest([]byte(body))}, Body: body}}
	for _, role := range []string{"lead", "builder"} {
		for _, limit := range []int{6000, 7400, 16000, 32000, 120000} {
			r := w.Routes[role]
			r.MaxInput = limit
			t.Run(fmt.Sprint(r.Provider, "-", limit), func(t *testing.T) {
				b, err := connectedRequest(j, w, r)
				if err != nil {
					t.Fatal(err)
				}
				f := unpack(t, b, r)
				sending := j
				sending.Task.Provider = r.Provider + "/" + r.Model
				var record *core.ModelRequest
				if !approveBody(sending, b, func(v *core.ModelRequest) error { record = v; return nil }) || record.Digest != core.Digest(b) || record.Bytes != len(b) || len(record.Forum) != len(f.Forum) {
					t.Fatal("final body did not match authorized envelope")
				}
				for i, row := range record.Forum {
					if row.ID != f.Forum[i].ID || row.Bytes != 480 || row.Total != 2000 || row.ID == "post_31" {
						t.Fatal("incorrect source lengths", row)
					}
				}
				if !slices.Equal(f.Permissions.Delegate, []string{"analyst", "builder"}) || f.Objective != j.Mission.Goal || len(f.History) != 1 || f.Role != "lead" {
					t.Fatal("lost objective, role, reads or grant")
				}
				header, got, ok := strings.Cut(f.History[0], "\n")
				if !ok || got == "" || !strings.HasPrefix(body, got) || !strings.Contains(header, path) || !utf8.ValidString(got) {
					t.Fatal("corrupt read", header)
				}
				if len(record.Files) != 1 || record.Files[0].Turn != 12 || record.Files[0].Bytes != len(got) || record.Files[0].Digest != core.Digest([]byte(got)) {
					t.Fatal("file excerpt did not match request", record.Files, len(got))
				}
				if len(got) != len(body) && !strings.HasSuffix(header, fmt.Sprintf("next offset %d", len(got))) {
					t.Fatal("bad continuation", header)
				}
				if !slices.ContainsFunc(f.Evidence, func(a core.Artifact) bool { return a.Passed && a.Verifies == "pass" }) || !slices.ContainsFunc(f.Evidence, func(a core.Artifact) bool { return a.Verifies == "fail" && !a.Passed }) {
					t.Fatal("lost authoritative verdicts", len(f.Evidence))
				}
				for _, denied := range []string{"withheld post", "synthetic-claude", "synthetic-open"} {
					if strings.Contains(string(b), denied) {
						t.Fatal("disallowed material reached context")
					}
				}
			})
		}
	}
	if !slices.Equal(j.Task.Grant.Delegate, original) {
		t.Fatal("assembling context mutated a signed job")
	}
	j.Mission.Goal = strings.Repeat("<&>", 1100)
	r := w.Routes["lead"]
	r.MaxInput = 6000
	if _, err := connectedRequest(j, w, r); !errors.Is(err, errContext) {
		t.Fatal("required instructions were discarded")
	}
}

func TestReadContinuationAndCatalog(t *testing.T) {
	body := strings.Repeat("ab\r中文🙂\n\"<&>\\", 700)
	var rebuilt strings.Builder
	for n := 0; n < 200 && rebuilt.Len() < len(body); n++ {
		r := core.ReadResult{ReadReceipt: core.ReadReceipt{Kind: "evidence", Offset: rebuilt.Len(), Size: len(body), Artifact: "prior"}, Body: body[rebuilt.Len():]}
		v, ok := presentRead(r, 749)
		header, got, _ := strings.Cut(v, "\n")
		if !ok || got == "" || width(v) > 749 || !utf8.ValidString(got) {
			t.Fatal("page", n, header)
		}
		rebuilt.WriteString(got)
		if rebuilt.Len() < len(body) && !strings.HasSuffix(header, "offset "+strconv.Itoa(rebuilt.Len())) {
			t.Fatal("lossy continuation", n)
		}
	}
	if rebuilt.String() != body {
		t.Fatal("lost bytes")
	}
	catalog := core.ReadResult{ReadReceipt: core.ReadReceipt{Kind: "catalog", Offset: 8, Listed: []string{"a", "b", "c"}}, Body: "a first\nb second\nc third\n", More: true}
	v, ok := presentRead(catalog, 66)
	header, items, _ := strings.Cut(v, "\n")
	if !ok || !strings.HasSuffix(header, fmt.Sprint(strings.Count(items, "\n")+8)) || !strings.HasSuffix(items, "\n") {
		t.Fatal("partial catalog record", v)
	}
}
func TestSmallRouteAndReviewerIsolation(t *testing.T) {
	j := largeJob()
	w := &configs(t).Workspaces[0]
	w.Routes = map[string]config.Route{"lead": w.Routes["lead"]}
	r := w.Routes["lead"]
	b, err := connectedRequest(j, w, r)
	if err != nil {
		t.Fatal(err)
	}
	f := unpack(t, b, r)
	if f.Permissions.Plan || len(f.Permissions.Delegate) != 0 || strings.Contains(string(b), "fork") {
		t.Fatal("offered unavailable roles")
	}
	j.Task.Role = "reviewer"
	b, err = connectedRequest(j, w, r)
	if err != nil {
		t.Fatal(err)
	}
	f = unpack(t, b, r)
	if len(f.Forum)+len(f.Evidence)+len(f.Children) != 0 || f.Permissions.Forum || f.Permissions.Plan || strings.Contains(string(b), "peer suggestion") {
		t.Fatal("reviewer saw peer inputs")
	}
}

func TestBoundedPrerequisiteInputs(t *testing.T) {
	w := &configs(t).Workspaces[0]
	j := largeJob()
	j.Task.History = nil
	for i := range 39 {
		j.Task.Needs = append(j.Task.Needs, core.Prerequisite{Name: fmt.Sprintf("Confidential-%02d", i), ID: core.ID("task"), Evidence: core.ID("artifact"), Check: core.ID("artifact")})
	}
	for _, role := range []string{"lead", "builder"} {
		for _, size := range []int{6000, 120000} {
			r := w.Routes[role]
			r.MaxInput = size
			b, err := connectedRequest(j, w, r)
			if err != nil {
				t.Fatal(err)
			}
			v := unpack(t, b, r)
			if v.PrerequisiteCount != 39 || len(v.Prerequisites) == 0 || !slices.Equal(v.Prerequisites, j.Task.Needs[:len(v.Prerequisites)]) {
				t.Fatal("incorrect prerequisite count or order", len(v.Prerequisites))
			}
			if (len(v.Prerequisites) == 39) != (size == 120000) {
				t.Fatal("wrong budget", size, len(v.Prerequisites))
			}
		}
	}
	j.Task.Role = "reviewer"
	r := w.Routes["reviewer"]
	b, err := connectedRequest(j, w, r)
	if err != nil || strings.Contains(string(b), "Confidential-") || strings.Contains(string(b), "prerequisite") {
		t.Fatal("peer metadata crossed the independent review boundary", err)
	}
}

func TestMeasurementCannotPresentPartialRanking(t *testing.T) {
	w := &configs(t).Workspaces[0]
	j := largeJob()
	m := project.Measurement{Name: "Rate", Group: "g", Trials: "n", Successes: "k", CSV: "g,k,n\n"}
	for i := range 12 {
		m.CSV += fmt.Sprintf("%s%d,%d,100\n", strings.Repeat("x", 40), i, i)
	}
	sub := project.Submission{Snapshot: j.Snapshot, Measurements: []project.Measurement{m}}
	b, err := sub.Prepare()
	if err != nil {
		t.Fatal(err)
	}
	a := core.Artifact{ID: "pooled", Author: "isa-system", Base: b[0].Digest, Title: m.Name, Kind: "baseline", Body: b[0].Summary(), Baseline: &b[0]}
	j.Artifacts = append([]core.Artifact{a}, j.Artifacts...)
	for _, limit := range []int{6000, 10000, 50000} {
		r := w.Routes["lead"]
		r.MaxInput = limit
		raw, err := connectedRequest(j, w, r)
		if err != nil {
			t.Fatal(err)
		}
		result := unpack(t, raw, r)
		i := slices.IndexFunc(result.Evidence, func(e core.Artifact) bool { return e.ID == a.ID })
		if i < 0 {
			t.Fatal("no way to inspect rates", limit)
		}
		body := result.Evidence[i].Body
		if (body != a.Body && body != a.RankedMeasurement() && !strings.Contains(body, "evidence by ID")) || limit == 50000 && !strings.Contains(body, "Lowest is ") {
			t.Fatal("incomplete measurement", body)
		}
	}
	small := core.Job{Mission: core.Mission{Mode: core.Local, Goal: "Compare rates.", Deliverable: "report"}, Task: core.Task{Role: "lead", Grant: core.Grant{Plan: true}}, Artifacts: []core.Artifact{a}}
	raw, _, err := devicePrompt(small)
	if err != nil || !strings.Contains(string(raw), "Highest is ") || !strings.Contains(string(raw), "Lowest is ") || !strings.Contains(string(raw), "0/100 = 0.00%") {
		t.Fatal("device missing measurement", err)
	}
	small.Task.Role = "reviewer"
	raw, _, err = devicePrompt(small)
	if err != nil || strings.Contains(string(raw), "Highest is ") || strings.Contains(string(raw), "0/100 = 0.00%") {
		t.Fatal("independent reviewer received measurement", err)
	}
}

func TestRepairDisclosure(t *testing.T) {
	w := &configs(t).Workspaces[0]
	w.Sandbox = &config.Sandbox{Snapshot: "source"}
	w.GitHub = &config.GitHub{RepairLimit: 2, Checks: map[string]int64{"restore": 53, "unrelated": 21}, RepairHints: map[string]string{"restore": "Retain locale", "unrelated": "do not include"}}
	j := largeJob()
	m := &j.Mission
	m.Publish = true
	m.RepairLimit = 2
	m.Repairing = true
	m.Candidate = "prior-candidate"
	m.Repairs = []core.Correction{{Check: core.Effect{Artifact: m.Candidate, Detail: "simulation of remote log text", Reference: "private-github-url", FailedChecks: []core.CheckFailure{{Name: "restore", App: 53, Run: 12345}}}}}
	for _, route := range []string{"lead", "builder"} {
		r := w.Routes[route]
		r.MaxInput = 6000
		for _, role := range []string{"lead", "builder", "reviewer"} {
			j.Task.Role = role
			j.Task.Reads = []core.ReadResult{{ReadReceipt: core.ReadReceipt{Turn: 12, Kind: "read", Path: "policy.js", Size: 4, Bytes: 4}, Body: "code"}}
			b, err := connectedRequest(j, w, r)
			if err != nil {
				t.Fatal(role, route, err)
			}
			f := unpack(t, b, r)
			if len(f.History) != 1 || !strings.Contains(f.History[0], "code") || !strings.Contains(string(b), "Retain locale") || strings.Contains(string(b), m.Candidate) != (role != "reviewer") {
				t.Fatal("missing or private context", role)
			}
			for _, bad := range []string{"do not include", "simulation of remote", "private-github-url", "12345"} {
				if strings.Contains(string(b), bad) {
					t.Fatal("unexpected context", role, bad)
				}
			}
			if role == "reviewer" && len(f.Forum)+len(f.Evidence)+len(f.Children) != 0 {
				t.Fatal("reviewer saw peers")
			}
		}
	}
	w.GitHub.Checks["restore"] = 54
	if _, err := connectedRequest(j, w, w.Routes["lead"]); err == nil {
		t.Fatal("trusted a different app")
	}
}

func TestDetachedPairChoices(t *testing.T) {
	w := &configs(t).Workspaces[0]
	const path = "src/check.js"
	first := project.Edit{Path: path, Before: "  if (!member && !invited) return false;\n", After: "  if (!member || !invited) return false;\n"}
	second := project.Edit{Path: path, Before: "  if (used > limit) return false;\n", After: "  if (used >= limit) return false;\n"}
	source := project.Snapshot{ID: "source", Name: "Check", Brief: "Review both limits.", Files: map[string]string{path: "function valid(member,invited,used,limit) {\n" + first.Before + second.Before + "  return true;\n}\n"}}
	review := project.ReviewHash(source, project.CheckInfo{}, nil)
	w.Sandbox = &config.Sandbox{Snapshot: source.ID, Function: &config.FunctionPin{PairStatements: true, Review: review}}
	j := core.Job{Mission: core.Mission{ID: "mission", Revision: 1, Snapshot: source.ID, Binding: "bound", DetachedPair: true, Mode: core.Connected, Goal: "Improve access", Deliverable: "change", SourceReview: review, Editable: []string{path}},
		Task: core.Task{Role: "lead", Name: "Lead", Depth: 1, Grant: core.Grant{Read: true, Plan: true, Delegate: []string{"builder"}}}, Snapshot: source}
	for i, edit := range []project.Edit{first, second} {
		next, diff, err := source.Apply([]project.Edit{edit})
		if err != nil {
			t.Fatal(err)
		}
		id := []string{"one", "two"}[i]
		j.Artifacts = append(j.Artifacts, core.Artifact{ID: id, Kind: "patch", Body: diff, Hash: next.Hash(), Base: source.Hash(), Edits: []project.Edit{edit}},
			core.Artifact{ID: id + "_result", Kind: "verdict", Body: "partial", Scores: &core.CheckScores{Baseline: 1, Candidate: 2 + i, Total: 4}, Hash: next.Hash(), Base: source.Hash(), Verifies: id})
	}
	for _, role := range []string{"lead", "builder"} {
		route := w.Routes[role]
		route.MaxInput = 14000
		j.Task.Provider = route.Provider + "/" + route.Model
		get := func(j core.Job) []core.Action {
			t.Helper()
			payload, err := connectedWithMenu(j, w, route, nil)
			if err != nil {
				t.Fatal(err)
			}
			return unpack(t, payload, route).IntegrationChoices
		}
		if choices := get(j); len(choices) != 1 || choices[0].Kind != "integrate" || !slices.Equal(choices[0].Parts, []string{"two", "one"}) || len(choices[0].Edits) != 0 {
			t.Fatal("expected one ranked pair", role, choices)
		}
		for i, bad := range []func(*core.Job){
			func(j *core.Job) { j.Task.Grant.Plan = false },
			func(j *core.Job) { j.Task.Grant.Delegate = nil },
			func(j *core.Job) { j.Artifacts = j.Artifacts[:3] },
			func(j *core.Job) { j.Artifacts[3].Base = "another base" },
			func(j *core.Job) { j.Artifacts[1].Scores = &core.CheckScores{Baseline: 1, Candidate: 2, Total: 5} },
			func(j *core.Job) { j.Artifacts[1].Scores = &core.CheckScores{Baseline: 2, Candidate: 2, Total: 4} },
			func(j *core.Job) { j.Artifacts[1].Passed = true },
			func(j *core.Job) { j.Mission.DetachedPair = false },
		} {
			other := j
			other.Artifacts = slices.Clone(j.Artifacts)
			bad(&other)
			if len(get(other)) > 0 {
				t.Fatal("unwarranted combination", i)
			}
		}

		// Finishing an assignment is different from selecting a patch for
		// publication. Only the coordinator that tested this pair can
		// report it as its own work.
		done := j
		done.Task.ID, done.Task.Role = "planner", "coordinator"
		done.Artifacts = append(slices.Clone(j.Artifacts),
			core.Artifact{ID: "both", Mission: j.Mission.ID, Revision: 1, Task: "planner", Kind: "patch", Parts: []core.Component{{Patch: "one"}, {Patch: "two"}}},
			core.Artifact{ID: "joint_verdict", Mission: j.Mission.ID, Revision: 1, Kind: "verdict", Verifies: "both", Passed: true})
		finish := func(v core.Job) framedTurn {
			t.Helper()
			payload, err := connectedWithMenu(v, w, route, nil)
			if err != nil {
				t.Fatal(err)
			}
			return unpack(t, payload, route)
		}
		firstTurn := j
		firstTurn.Artifacts = nil
		if first := finish(firstTurn); first.AssignmentAction == nil || first.AssignmentAction.Kind != "fork" || len(first.AssignmentAction.Team) != 1 || first.AssignmentAction.Team[0].Role != "builder" || first.ReadAction != nil {
			t.Fatal("unfocused initial assignment", first)
		}
		firstTurn.Artifacts = j.Artifacts[:2]
		if step := finish(firstTurn); step.AssignmentAction == nil || !strings.Contains(step.AssignmentAction.Team[0].Goal, "different") {
			t.Fatal("failed to distinguish prior edit", step)
		}
		firstTurn.Task.Grant.Plan = false
		if step := finish(firstTurn); step.AssignmentAction != nil {
			t.Fatal("unavailable assignment", step)
		}
		f := finish(done)
		if a := f.ReportAction; a == nil || a.Kind != "report" || !strings.Contains(a.Text, "both") || a.Artifact != "" || f.ReadAction != nil || f.DeliveryAction != nil || len(f.IntegrationChoices) != 0 {
			t.Fatalf("coordinator report %s: %+v", route.Provider, f)
		}
		for i, change := range []func(*core.Job){
			func(v *core.Job) { v.Task.ID = "other" },
			func(v *core.Job) { v.Task.Role = "lead" },
			func(v *core.Job) { v.Artifacts[4].Revision++ },
			func(v *core.Job) { v.Artifacts[4].Mission = "different" },
			func(v *core.Job) { v.Artifacts[4].Parts = nil },
			func(v *core.Job) { v.Artifacts[5].Verifies = "one" },
			func(v *core.Job) { v.Artifacts[5].Passed = false },
		} {
			v := done
			v.Artifacts = slices.Clone(done.Artifacts)
			change(&v)
			r := finish(v)
			if r.ReportAction != nil || (v.Task.Role == "lead" && r.DeliveryAction == nil) {
				t.Fatal("wrong return path", i)
			}
		}
		w.Sandbox.Function.PairStatements = false
		if b, err := connectedWithMenu(j, w, route, nil); err == nil || len(b) != 0 {
			t.Fatal("invalid configuration reached transport")
		}
		w.Sandbox.Function.PairStatements = true
	}
}
