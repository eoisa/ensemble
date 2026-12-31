package providers

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
)

func TestConnectedStatementOptions(t *testing.T) {
	w := &configs(t).Workspaces[0]
	const path = "src/check.js"
	const src = "function valid(x) {\r\n  if (x > 0) return true;\r\n  return false;\r\n}\r\n"
	j := largeJob()
	j.Snapshot.Files = map[string]string{path: src}
	j.Snapshot.Brief = "Review the supplied function."
	j.Artifacts = nil
	j.Posts = nil
	j.Children = nil
	j.Task = core.Task{Role: "builder", Grant: core.Grant{Edit: true, Read: true}, Name: "build", Goal: "Correct a boundary.", Turn: 1}
	j.Mission.SourceReview = project.ReviewHash(j.Snapshot, project.CheckInfo{}, nil)
	j.Mission.Editable = []string{path}
	w.Sandbox = &config.Sandbox{Snapshot: j.Snapshot.ID}
	r := core.ReadResult{ReadReceipt: core.ReadReceipt{Turn: 1, Kind: "read", Path: path, Size: len(src), Bytes: len(src), Digest: core.Digest([]byte(src))}, Body: src}
	for _, role := range []string{"lead", "builder"} {
		route := w.Routes[role]
		route.MaxInput = 14000
		j.Task.Provider = route.Provider + "/" + route.Model
		j.Task.Reads = nil
		j.Task.History = []string{fileObservation(r, src)}
		var choices []statement
		b, err := connectedWithMenu(j, w, route, &choices)
		if err != nil || len(choices) != 0 || !strings.Contains(string(b), "no patch action") {
			t.Fatal("unread file", err)
		}
		j.Task.History = nil
		j.Task.Reads = []core.ReadResult{r}
		b, err = connectedWithMenu(j, w, route, &choices)
		if err != nil || len(choices) != 2 || choices[0].Line != 2 || choices[1].Line != 3 {
			t.Fatal("missing choices", choices, err)
		}
		retry := j
		retry.Task.Failures = 1
		var second []statement
		body, err := connectedWithMenu(retry, w, route, &second)
		if err != nil || len(second) != 2 || choices[0].Untested != "" || second[0].Untested != "if (x >= 0) return true;" || second[1].Untested != "" || !strings.Contains(string(body), "An earlier action failed") {
			t.Fatal("invalid reply did not change the next options", choices, second, err)
		}
		tested, ok := replaceStatement(`{"kind":"try","option":1,"text":"Include equality."}`, second)
		if !ok || len(tested.Edits) != 1 || tested.Edits[0].After != "  if (x >= 0) return true;\r\n" {
			t.Fatal("unwarranted retry", tested)
		}
		var submitted *core.ModelRequest
		if !approveBody(j, b, func(m *core.ModelRequest) error { submitted = m; return nil }) || submitted == nil || len(submitted.Files) != 1 ||
			submitted.Files[0].Bytes != len(src) || submitted.Files[0].Digest != r.Digest {
			t.Fatal("unsealed source")
		}
		raw := `{"kind":"replace","option":1,"replacement":"if (x >= 0) return true;","text":"Include zero"}`
		a, ok := replaceStatement(raw, choices)
		if !ok || a.Kind != "patch" || len(a.Edits) != 1 || a.Edits[0].After != "  if (x >= 0) return true;\r\n" || !(project.CheckInfo{Path: path}).Allows(j.Snapshot, a.Edits) {
			t.Fatal("lost formatting", a)
		}
		for _, suffix := range []string{"\\n", "\\r\\n", "\\r\\n  return false;\\r\\n"} {
			withEOL, ok := replaceStatement(strings.Replace(raw, "true;", "true;"+suffix, 1), choices)
			if !ok || len(withEOL.Edits) != 1 || withEOL.Edits[0] != a.Edits[0] {
				t.Fatal("different final newline", suffix)
			}
		}
		for _, bad := range []string{
			strings.Replace(raw, "true;", "true;\\n\\n", 1), strings.Replace(raw, "true;", "true;\\n  return false;\\n", 1), strings.Replace(raw, "true;", "true;\\n  return true;\\r\\n", 1), strings.Replace(raw, "true;", "true;\\r", 1),
			strings.Replace(raw, "option\":1", "option\":0", 1), strings.Replace(raw, "option\":1", "option\":3", 1),
			strings.Replace(raw, "true;", "true;\\nreturn false;", 1), strings.Replace(raw, "true;", "true;return false;", 1),
			strings.Replace(raw, "true;", "true;\\u2028", 1), strings.Replace(raw, "replacement", "hidden", 1),
			strings.Replace(raw, "\"option\":1", "\"option\":2,\"option\":1", 1),
			strings.Replace(raw, "{", `{"path":"src/admin.js",`, 1), strings.Replace(raw, ">=", ">", 1),
		} {
			if _, ok := replaceStatement(bad, choices); ok {
				t.Fatal("unexpected proposal", bad)
			}
		}
		j.Task.Reads[0].Body = strings.Replace(src, "true", "fake", 1)
		if _, err := connectedWithMenu(j, w, route, &choices); err != nil || len(choices) != 0 {
			t.Fatal("altered read", err)
		}
		j.Task.Reads = []core.ReadResult{r}
		j.Task.Reads[0].Body = src[:strings.Index(src, "true")]
		j.Task.Reads[0].Bytes = len(j.Task.Reads[0].Body)
		j.Task.Reads[0].Digest = core.Digest([]byte(j.Task.Reads[0].Body))
		if _, err := connectedWithMenu(j, w, route, &choices); err != nil || len(choices) != 0 {
			t.Fatal("partial line", err)
		}
		j.Task.Reads = []core.ReadResult{r}
		j.Mission.Editable = []string{"src/other.js"}
		if _, err := connectedWithMenu(j, w, route, &choices); err != nil || len(choices) != 0 {
			t.Fatal("unauthorized file", err)
		}
		j.Mission.Editable = []string{path}
	}
}

func TestStatementBoundToReply(t *testing.T) {
	c := configs(t)
	route := c.Workspaces[0].Routes["lead"]
	body, _ := json.Marshal(map[string]any{"id": "resp_one", "model": route.Model, "status": "completed", "usage": map[string]int{"input_tokens": 401, "output_tokens": 80},
		"output": []any{map[string]any{"type": "message", "content": []any{map[string]any{"type": "output_text", "text": `{"kind":"replace","option":1,"replacement":"return true;","text":"Adjust."}`}}}}})
	expected := interpret(route, body, statement{Option: 1, Path: "src/a.js", Before: "  return false;\n"})
	noMenu := interpret(route, body)
	if expected.Action.Kind != "patch" || expected.Charge == 0 || expected.Charge != noMenu.Charge || !noMenu.Retryable || noMenu.Failure == "" || noMenu.Uncertain {
		t.Fatal(expected, noMenu)
	}
}

func TestStatementAlternative(t *testing.T) {
	opt := statement{Option: 2, Line: 3, Path: "src/checkout.js", Before: "  if (units >= limit) return false;\n"}
	attempted := project.Edit{Path: opt.Path, Before: opt.Before, After: "  if (units >= limit) return true;\n"}
	edit := core.Artifact{ID: "first", Kind: "patch", Edits: []project.Edit{attempted}}
	verdict := core.Artifact{Kind: "verdict", Verifies: "first"}
	prior := []core.Artifact{edit, verdict}
	if got := opt.alternative(prior); got != "if (units > limit) return false;" {
		t.Fatal(got)
	}
	tested := attempted
	tested.After = "  if (units > limit) return false;\n"
	approved := verdict
	approved.Passed = true
	for _, other := range [][]core.Artifact{nil, {edit}, {verdict}, {edit, approved}, {edit, verdict, {ID: "another", Kind: "patch", Edits: []project.Edit{tested}}}} {
		if opt.alternative(other) != "" {
			t.Fatal("unwarranted or duplicated suggestion", other)
		}
	}
	unrelated := opt
	unrelated.Path = "src/other.js"
	if unrelated.alternative(prior) != "" {
		t.Fatal("used another path")
	}
}

func TestConfirmedStatementChoice(t *testing.T) {
	opt := statement{Option: 1, Line: 10, Path: "src/checkout.js", Before: "  if (units >= limit) return false;\n"}
	raw := `{"kind":"try","option":1,"text":"Confirm equality."}`
	if _, ok := replaceStatement(raw, []statement{opt}); ok {
		t.Fatal("missing option")
	}
	opt.Untested = "if (units > limit) return false;"
	choices := []statement{opt}
	a, ok := replaceStatement(raw, choices)
	if !ok || len(a.Edits) != 1 || a.Edits[0].After != "  if (units > limit) return false;\n" || a.Edits[0].Before != opt.Before {
		t.Fatal("changed selected line")
	}
	for _, other := range []string{strings.Replace(raw, "1", "2", 1), strings.Replace(raw, "{", `{"replacement":"return true;",`, 1), strings.Replace(raw, "{", `{"path":"other",`, 1)} {
		if _, ok := replaceStatement(other, choices); ok {
			t.Fatal("invalid option", other)
		}
	}
}

func TestExplicitDeliveryChoice(t *testing.T) {
	w := &configs(t).Workspaces[0]
	route := w.Routes["lead"]
	route.MaxInput = 14000
	j := largeJob()
	j.Snapshot.Files = map[string]string{"src/example.js": "function ok(x){\n  return x;\n}\n"}
	j.Mission.SourceReview = strings.Repeat("b", 64)
	j.Children = nil
	j.Posts = nil
	j.Task.Reads = nil
	j.Task.History = nil
	j.Artifacts = []core.Artifact{{ID: "first", Kind: "patch"}, {ID: "check_one", Kind: "verdict", Verifies: "first"}, {ID: "second", Kind: "patch"}, {ID: "check_two", Kind: "verdict", Verifies: "second", Passed: true}}
	for _, both := range []bool{false, true} {
		j.Artifacts[1].Passed = both
		body, err := connectedRequest(j, w, route)
		if err != nil {
			t.Fatal(err)
		}
		var envelope struct{ Input string }
		var payload struct{ DeliveryAction *core.Action }
		if json.Unmarshal(body, &envelope) != nil || json.Unmarshal([]byte(envelope.Input), &payload) != nil {
			t.Fatal("invalid payload")
		}
		a := payload.DeliveryAction
		if both && a != nil || !both && (a == nil || a.Kind != "deliver" || a.Artifact != "second") {
			t.Fatal("ambiguous selection", a)
		}
	}
}

func TestUntriedConditionInPairedRequest(t *testing.T) {
	w := &configs(t).Workspaces[0]
	const path = "src/access.js"
	const first = "  if (!member && !invited) return false;\r\n"
	const second = "  if (used > limit) return false;\r\n"
	const src = "function valid(member,invited,used,limit) {\r\n" + first + second + "  return true;\r\n}\r\n"
	source := project.Snapshot{ID: "assigned", Name: "Access", Brief: "Check access", Files: map[string]string{path: src}}
	review := project.ReviewHash(source, project.CheckInfo{}, nil)
	w.Sandbox = &config.Sandbox{Snapshot: source.ID, Function: &config.FunctionPin{PairStatements: true, Review: review}}
	r := core.ReadResult{ReadReceipt: core.ReadReceipt{Turn: 1, Kind: "read", Path: path, Size: len(src), Bytes: len(src), Digest: core.Digest([]byte(src))}, Body: src}
	j := core.Job{Mission: core.Mission{ID: "mission", Revision: 1, Snapshot: source.ID, Binding: "bound", DetachedPair: true, Mode: core.Connected, Goal: "Improve access", Deliverable: "change", SourceReview: review, Editable: []string{path}},
		Task: core.Task{Role: "builder", Grant: core.Grant{Edit: true, Read: true}, Name: "build", Goal: "Check a different condition.", Turn: 1, Reads: []core.ReadResult{r}}, Snapshot: source}
	edit := project.Edit{Path: path, Before: first, After: strings.Replace(first, "&&", "||", 1)}
	next, diff, err := source.Apply([]project.Edit{edit})
	if err != nil {
		t.Fatal(err)
	}
	j.Artifacts = []core.Artifact{
		{ID: "prior", Mission: "mission", Revision: 1, Kind: "patch", Body: diff, Hash: next.Hash(), Base: source.Hash(), Edits: []project.Edit{edit}},
		{ID: "grade", Mission: "mission", Revision: 1, Kind: "verdict", Body: "partial", Scores: &core.CheckScores{Baseline: 1, Candidate: 2, Total: 4}, Hash: next.Hash(), Base: source.Hash(), Verifies: "prior"},
	}
	for _, role := range []string{"lead", "builder"} {
		route := w.Routes[role]
		route.MaxInput = 14000
		j.Task.Provider = route.Provider + "/" + route.Model
		get := func(v core.Job) []statement {
			t.Helper()
			var choices []statement
			b, err := connectedWithMenu(v, w, route, &choices)
			if err != nil {
				t.Fatal(err)
			}
			wire := unpack(t, b, route)
			actual, _ := json.Marshal(wire.Statements)
			want, _ := json.Marshal(choices)
			if string(actual) != string(want) {
				t.Fatalf("menu changed in transit: %s vs %s", actual, want)
			}
			return choices
		}
		firstAttempt := j
		firstAttempt.Artifacts = nil
		firstAttempt.Task.Failures = 1
		retry := get(firstAttempt)
		if len(retry) != 3 || retry[0].Untested != strings.TrimSpace(edit.After) || !strings.Contains(retry[1].Untested, ">=") || retry[2].Untested != "" {
			t.Fatal("retry choices", retry)
		}
		// Once peers have made a compatible pair, even a surplus
		// builder can finish without proposing an overlapping change.
		covered := j
		change := project.Edit{Path: path, Before: second, After: strings.Replace(second, ">", ">=", 1)}
		fixed, _, err := source.Apply([]project.Edit{change})
		if err != nil {
			t.Fatal(err)
		}
		covered.Artifacts = append(append([]core.Artifact{}, j.Artifacts...),
			core.Artifact{ID: "also", Mission: "mission", Revision: 1, Kind: "patch", Base: source.Hash(), Hash: fixed.Hash(), Edits: []project.Edit{change}},
			core.Artifact{ID: "also_grade", Mission: "mission", Revision: 1, Kind: "verdict", Base: source.Hash(), Hash: fixed.Hash(), Verifies: "also", Scores: &core.CheckScores{Baseline: 1, Candidate: 3, Total: 4}})
		guidance := func(v core.Job) *core.Action {
			t.Helper()
			body, err := connectedWithMenu(v, w, route, nil)
			if err != nil {
				t.Fatal(err)
			}
			return unpack(t, body, route).ReportAction
		}
		if r := guidance(covered); r == nil || r.Kind != "report" || len(r.Parts) != 0 || r.Artifact != "" {
			t.Fatal("no way to avoid duplicate work", r)
		}
		unread := covered
		unread.Task.Reads = nil
		if r := guidance(unread); r != nil {
			t.Fatal("skipped read", r)
		}
		if r := guidance(j); r != nil {
			t.Fatal("abandoned an untried condition", r)
		}
		c := get(j)
		if len(c) != 1 || c[0].Option != 1 || c[0].Line != 3 || c[0].Before != second {
			t.Fatalf("duplicated sibling edit: %+v", c)
		}
		a, ok := replaceStatement(`{"kind":"try","option":1,"text":"Check equality."}`, c)
		if !ok || len(a.Edits) != 1 || a.Edits[0].Before != second || a.Edits[0].After != strings.Replace(second, ">", ">=", 1) {
			t.Fatalf("wrong statement: %+v", a)
		}
		for i, change := range []func(*core.Job){
			func(v *core.Job) { v.Artifacts = nil },
			func(v *core.Job) { v.Artifacts = v.Artifacts[:1] },
			func(v *core.Job) { v.Artifacts[1].Hash = "wrong" },
			func(v *core.Job) { v.Artifacts[1].Revision++ },
			func(v *core.Job) { v.Artifacts[0].Mission = "different" },
			func(v *core.Job) { v.Artifacts[1].Scores = &core.CheckScores{Baseline: 2, Candidate: 1, Total: 3} },
			func(v *core.Job) { v.Artifacts[1].Passed = true },
			func(v *core.Job) { v.Mission.DetachedPair = false },
			func(v *core.Job) {
				v.Artifacts = append(v.Artifacts, core.Artifact{ID: "other", Mission: "mission", Revision: 1, Kind: "patch", Edits: a.Edits})
			},
		} {
			v := j
			v.Artifacts = append([]core.Artifact(nil), j.Artifacts...)
			change(&v)
			if got := get(v); len(got) != 3 || got[0].Before != first || got[1].Before != second || (!v.Mission.DetachedPair && got[1].Untested != "") {
				t.Fatal("unwarranted restriction", i, got)
			}
		}
	}
}

func TestConditionOptionsKeepVisibleOperands(t *testing.T) {
	const line = "  if (!member || invited) return false;\n"
	const source = "function enter(member, invited) {\n" + line + "}\n"
	s := statement{Option: 1, Path: "access.js", Before: line}
	value := s.conditionOption(source, nil)
	if value != "if (!member && invited) return false;" {
		t.Fatal(value)
	}
	edit := project.Edit{Path: s.Path, Before: line, After: styleFunctionLine(s.Before, value)}
	for _, a := range []core.Artifact{{Kind: "patch", Edits: []project.Edit{edit}}, {Kind: "patch", Edits: []project.Edit{{Path: "other"}, edit}}} {
		if s.conditionOption(source, []core.Artifact{a}) != "" {
			t.Fatal("repeated earlier change")
		}
	}
	if s.conditionOption("function enter(member, owner) {\n"+line+"}\n", nil) != "" {
		t.Fatal("used unknown operand")
	}
	s.Before = "  if (!member || lookup(invited)) return false;\n"
	if s.conditionOption(source, nil) != "" {
		t.Fatal("changed a call")
	}
}

func TestPromptOperators(t *testing.T) {
	const code = `if (enabled && count >= minimum && label !== "\u003c") return "ready";`
	for _, role := range []string{"lead", "builder"} {
		r := configs(t).Workspaces[0].Routes[role]
		f := frame{data: map[string]any{"statement": code}, route: r}
		b, err := f.encode()
		if err != nil {
			t.Fatal(err)
		}
		var outer struct {
			Input    string
			Messages []struct{ Content string }
		}
		if err = json.Unmarshal(b, &outer); err != nil {
			t.Fatal(err)
		}
		inner := outer.Input
		if r.Provider == "anthropic" {
			inner = outer.Messages[0].Content
		}
		var data struct{ Statement string }
		if !strings.Contains(inner, "&& count >= minimum &&") || json.Unmarshal([]byte(inner), &data) != nil || data.Statement != code {
			t.Fatal(r.Provider, inner)
		}
	}
}
