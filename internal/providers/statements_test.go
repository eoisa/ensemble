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
