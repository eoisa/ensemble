package providers

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/fixture"
	"github.com/eoisa/ensemble/internal/project"
)

func deviceJob() core.Job {
	return core.Job{
		Scope:    core.Scope{Tenant: "test", Space: "product"},
		Mission:  core.Mission{Mode: core.Local, LocalModel: core.DeviceModel, Goal: "Improve onboarding", Deliverable: "change", Snapshot: fixture.Source().ID},
		Task:     core.Task{Role: "builder", Provider: "local/" + core.DeviceModel, Grant: core.Grant{Read: true, Edit: true}},
		Snapshot: fixture.Source(),
	}
}

func supplyRead(j *core.Job, path string, body string) {
	j.Task.Turn = 1
	j.Task.History = []string{"File " + path + "\n" + body}
	j.Task.Reads = []core.ReadResult{{ReadReceipt: core.ReadReceipt{Turn: 1, Kind: "read", Path: path, Size: len(body), Bytes: len(body), Digest: core.Digest([]byte(body))}}}
}

func TestDeviceUsesPrivateSocketOnly(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "ensemble-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	module := filepath.Join(dir, "checker.wasm")
	if err := os.WriteFile(module, []byte("\x00asmtest"), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "engine.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	if err = os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	server := http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "localhost" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("wrong socket audience")
		}
		calls.Add(1)
		switch r.URL.Path {
		case "/v1/models":
			io.WriteString(w, `{"data":[{"id":"ensemble-qwen3-4b"}]}`)
		case "/v1/chat/completions":
			var body map[string]any
			if json.NewDecoder(r.Body).Decode(&body) != nil || body["tools"] != nil || body["model"] != core.DeviceModel || body["response_format"] == nil || body["stream"] != true || body["stream_options"] == nil || r.Header.Get("Accept") != "text/event-stream" {
				t.Error("bad request")
			}
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, localStream)
		default:
			t.Error("unapproved endpoint", r.URL.Path)
		}
	})}
	go server.Serve(listener)
	defer server.Close()
	if err := os.Chmod(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenDevice(t.Context(), path, module); err == nil {
		t.Fatal("non-private directory accepted")
	}
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"http://127.0.0.1:8000", "relative.sock", module} {
		if _, err := OpenDevice(t.Context(), bad, module); err == nil {
			t.Fatal("invalid address accepted", bad)
		}
	}
	d, err := OpenDevice(t.Context(), path, module)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	j := deviceJob()
	j.Mission.Binding = d.Binding()
	g := Gateway{Device: d, Config: &config.Config{Demo: true, Workspaces: []config.Workspace{{Scope: j.Scope}}}}
	out := g.Dispatch(t.Context(), j, admitFixture)
	if out.Action.Kind != "read" || out.Input != 250 || out.Output != 12 || out.Charge != 0 || !strings.Contains(out.Observation, "0/6") {
		t.Fatal(out)
	}
	for _, change := range []func(*core.Job){
		func(c *core.Job) { c.Mission.Publish = true },
		func(c *core.Job) { c.Mission.Mode = core.Connected },
		func(c *core.Job) { c.Mission.Binding = "changed" },
		func(c *core.Job) { c.Mission.LocalModel = "another" },
		func(c *core.Job) { c.Task.Provider = "cloud" },
		func(c *core.Job) { c.Reservation = 1 },
		func(c *core.Job) { c.Scope.Tenant = "other" },
	} {
		copy := j
		change(&copy)
		if g.Dispatch(t.Context(), copy, admitFixture).Failure == "" {
			t.Fatal("unapproved model access")
		}
	}
	g.Config.Demo = false
	if g.Dispatch(t.Context(), j, admitFixture).Failure == "" || calls.Load() != 2 {
		t.Fatal("hosted route reached a local model")
	}
}

func TestDeviceActionAndReviewContext(t *testing.T) {
	j := deviceJob()
	decode := func(action string) core.Outcome {
		raw, _ := json.Marshal(schema{"id": "response_1", "model": core.DeviceModel, "choices": []schema{{"finish_reason": "stop", "message": schema{"content": action}}}, "usage": schema{"prompt_tokens": 55, "completion_tokens": 12}})
		var reply deviceReply
		if err := json.Unmarshal(raw, &reply); err != nil {
			t.Fatal(err)
		}
		_, opts, err := devicePrompt(j)
		if err != nil {
			t.Fatal(err)
		}
		return deviceResult(j, reply, opts)
	}
	patch := `{"kind":"patch","path":"src/invite.js","line":6,"replacement":"","text":"Restore the destination"}`
	if decode(patch).Failure == "" {
		t.Fatal("edited unread source")
	}
	supplyRead(&j, fixture.File, j.Snapshot.Files[fixture.File])
	got := decode(patch)
	if got.Failure != "" || len(got.Action.Edits) != 1 || got.Action.Edits[0] != fixture.Patch()[0] {
		t.Fatal(got)
	}
	for _, bad := range []string{`{"kind":"verdict"}`, `{"kind":"patch","edits":[{}]}`, `{"kind":"read","kind":"patch"}`, `{"kind":"command","cmd":"irrelevant"}`, strings.Replace(patch, ":6", ":999", 1),
		strings.Replace(patch, ":6", ":5", 1),
		strings.Replace(patch, `"replacement":"",`, "", 1),
		strings.Replace(patch, `"replacement":""`, `"replacement":"one\ntwo"`, 1),
		`{"kind":"read","path":"src/invite.js"}`, `{"kind":"report","text":"I am done"}`,
		`{"kind":"patch","path":"src/invite.js","line":6,"replacement":null,"text":"Remove"}`,
		`{"kind":"patch","path":"src/invite.js","line":6,"replacement":"","text":"Remove","team":[]}`} {
		if decode(bad).Failure == "" {
			t.Fatal("invalid action", bad)
		}
	}
	j.Task = core.Task{Role: "reviewer", Grant: core.Grant{Read: true}}
	j.Posts = []core.Post{{Text: "private peer content"}}
	j.Artifacts = []core.Artifact{{Kind: "finding", Body: "private peer report"}}
	b, _, err := devicePrompt(j)
	if err != nil || strings.Contains(string(b), "private peer") {
		t.Fatal("reviewer contaminated", err)
	}
}

func TestDeviceRepairPrunesFailedDeletions(t *testing.T) {
	j := deviceJob()
	supplyRead(&j, fixture.File, j.Snapshot.Files[fixture.File])
	j.Artifacts = []core.Artifact{
		{Kind: "patch", ID: "attempt_1", Edits: []project.Edit{{Path: fixture.File, Before: "  if (!invite) return user.defaultWorkspace;\n"}}},
		{Kind: "verdict", Verifies: "attempt_1", Passed: false},
	}
	_, opts, err := devicePrompt(j)
	if err != nil {
		t.Fatal(err)
	}
	raw := `{"kind":"patch","path":"src/invite.js","line":3,"text":"Repair behavior","replacement":""}`
	if allowedAction(opts, raw) || !allowedAction(opts, strings.Replace(raw, ":3", ":6", 1)) {
		t.Fatal("repair options retained an identical rejected change or excluded other options")
	}
}

func TestReportGrounding(t *testing.T) {
	j := deviceJob()
	j.Mission.Deliverable = "report"
	j.Task = core.Task{Role: "lead", Grant: core.Grant{Plan: true, Read: true}, Turn: 5}
	j.Children = []core.Task{{Role: "analyst", State: "accepted"}}
	j.Artifacts = []core.Artifact{{Kind: "baseline", Title: "Measured baseline · events.csv", Body: fixture.Observe(j.Snapshot, "events.csv")}}
	_, opts, err := devicePrompt(j)
	if err != nil {
		t.Fatal(err)
	}
	read := `{"kind":"read","path":"src/invite.js"}`
	finish := `{"measure":"destination"}`
	if !allowedAction(opts, read) || allowedAction(opts, finish) {
		t.Fatal("missing source was skipped")
	}
	j.Artifacts = append(j.Artifacts, core.Artifact{Kind: "baseline", Title: "Measured baseline · " + fixture.File, Body: fixture.Observe(j.Snapshot, fixture.File)})
	_, opts, err = devicePrompt(j)
	if err != nil || allowedAction(opts, read) || !allowedAction(opts, finish) {
		t.Fatal("report cannot finish after observations", err)
	}
	if allowedAction(opts, `{"kind":"deliver","text":"Read the same file again"}`) {
		t.Fatal("missing measure passed")
	}
	choice := deviceChoice{Reason: "stop"}
	choice.Message.Content = finish
	v := deviceReply{Model: core.DeviceModel, ID: core.ID("response"), Usage: deviceUsage{100, 10, 110}, Choices: []deviceChoice{choice}}
	out := deviceResult(j, v, opts)
	if out.Failure != "" || out.Measure != "destination" || !strings.Contains(out.Action.Text, "right workspace") {
		t.Fatal("missing proposal", out.Failure, out.Measure)
	}
	v.Choices[0].Message.Content = `{"measure":"stop"}`
	out = deviceResult(j, v, opts)
	if out.Failure != "" || out.Measure != "" || out.Action.Kind != "block" {
		t.Fatal("missing safe stop", out.Failure)
	}
	for _, other := range []string{"Eligible visits", "", "Proposed\\nmeasurement", strings.Repeat("x", 221)} {
		v.Choices[0].Message.Content = strings.Replace(finish, `"destination"`, `"`+other+`"`, 1)
		out = deviceResult(j, v, opts)
		if out.Failure == "" || out.Measure != "" {
			t.Fatal("bad check", other)
		}
	}
}

func TestFunctionPromptIsolation(t *testing.T) {
	for _, tt := range []struct{ before, after, want string }{
		{"  if (a <= b) return \"go\";\n", "if (a < b) return 'go';", "  if (a < b) return \"go\";\n"},
		{"\treturn 'wait';\r\n", "  return \"wait\";", "\treturn 'wait';\r\n"},
		{"return 'yes';", " return \"no\";", "return \"no\";"},
		{"  return a;\n", "", ""},
		{"  return a;\n", "return a + 1;", "  return a + 1;\n"},
		{"  return a;\n", "return a + 1", "  return a + 1;\n"},
		{"  return a;\n", "x", "  x\n"},
	} {
		if got := styleFunctionLine(tt.before, tt.after); got != tt.want {
			t.Fatal(tt, got)
		}
	}
	j := deviceJob()
	j.Mission.Snapshot = "src_new"
	j.Snapshot.ID = j.Mission.Snapshot
	j.Mission.Checks = &project.CheckInfo{Count: 6, Path: "src/approved.js", Function: "setup", Digest: "opaque"}
	j.Snapshot.Files = map[string]string{"src/other.js": "unexpected", "src/approved.js": "function setup(n) {\n  return n;\n}"}
	for i := range 99 {
		j.Snapshot.Files[fmt.Sprintf("extra%d.js", i)] = "x"
	}
	body, _, err := devicePrompt(j)
	if err != nil || !strings.Contains(string(body), "src/approved.js") {
		t.Fatal("approved file dropped", err)
	}
	j.Checks = &project.FunctionChecks{}
	if _, _, err = devicePrompt(j); err == nil {
		t.Fatal("leaked check job into a model request")
	}
}

func TestBoundedRepair(t *testing.T) {
	for _, test := range []struct{ before, after string }{
		{"if (completed <= required) return 'next';", "if (completed < required) return 'next';"},
		{"if (age<16) return false;", "if (age<=16) return false;"},
		{"if (n > -1) return n;", "if (n >= -1) return n;"},
		{"if (n>=remaining) return false;", "if (n>remaining) return false;"},
		{"if (text == 'a < b') return false;", ""},
		{"if (n < 10 || n > 100) return false;", ""},
		{"if (n < 10) return false; // hint", ""},
		{"return a < b;", ""},
		{"if (!flag) return label;", "if (flag) return label;"},
		{"if (userEnabled) return label;", "if (!userEnabled) return label;"},
		{"if (!flag || blocked) return label;", ""},
	} {
		j := deviceJob()
		const path = "src/code.js"
		old := "  " + test.before + "\n"
		code := "function entry(n) {\n" + old + "  return true;\n}\n"
		supplyRead(&j, path, code)
		j.Snapshot.Files = map[string]string{path: code}
		j.Mission.Checks = &project.CheckInfo{Count: 3, Function: "entry", Path: path}
		j.Artifacts = []core.Artifact{{ID: "first", Kind: "patch", Edits: []project.Edit{{Path: path, Before: old, After: "  return 3;\n"}}}}
		lines := strings.SplitAfter(code, "\n")
		check := func(expected string) {
			t.Helper()
			n, after := boundaryRepair(j, lines, []int{2, 3})
			if n == 0 && expected != "" || n != 0 && n != 2 || strings.TrimSpace(after) != expected {
				t.Fatal(test.before, n, after)
			}
		}
		check("")
		j.Artifacts = append(j.Artifacts, core.Artifact{Kind: "verdict", Verifies: "first"})
		check(test.after)
		if test.after != "" {
			j.Artifacts = append(j.Artifacts, core.Artifact{ID: "second", Kind: "patch", Edits: []project.Edit{{Path: path, Before: old, After: "  " + test.after + "\n"}}})
			check("")
		}
	}
}

func TestTypedRepairChoice(t *testing.T) {
	j := deviceJob()
	const path = "src/rate.js"
	const src = "function rate(n, all, spare) {\n  if (n > all) return 60;\n  return Math.round(n / all);\n}\n"
	j.Mission.Snapshot, j.Snapshot.ID = "src_billing", "src_billing"
	j.Mission.Checks = &project.CheckInfo{Count: 6, Path: path, Function: "rate", Digest: "opaque"}
	j.Snapshot.Files = map[string]string{path: src}
	supplyRead(&j, path, src)
	if len(repairOptions(j)) != 0 {
		t.Fatal("repair on first turn")
	}
	j.Task.Failures = 1
	j.Task.Turn = 2
	options := repairOptions(j)
	expected := []string{"if (n >= all) return 60;", "return Math.round(60 * n / all);", "return Math.round(n / all - spare);", "return Math.round(n / all + spare);"}
	if len(options) != len(expected) {
		t.Fatal(options)
	}
	body, opts, err := devicePrompt(j)
	if err != nil || !strings.Contains(string(body), "repairOptions") {
		t.Fatal(string(body), err)
	}
	decode := func(i int) core.Outcome {
		result := deviceReply{ID: "receipt", Model: core.DeviceModel, Usage: deviceUsage{Input: 30, Output: 25}, Choices: []deviceChoice{{Reason: "stop"}}}
		result.Choices[0].Message.Content = fmt.Sprintf(`{"kind":"try","option":%d,"text":"Try this."}`, i)
		return deviceResult(j, result, opts)
	}
	if decode(0).Failure == "" || decode(len(options)+1).Failure == "" {
		t.Fatal("accepted out of range choice")
	}
	for i, o := range options {
		if o.Option != i+1 || o.Replacement != expected[i] {
			t.Fatal(o)
		}
		result := decode(o.Option)
		if result.Action.Kind != "patch" || len(result.Action.Edits) != 1 || !j.Mission.Checks.Allows(j.Snapshot, result.Action.Edits) ||
			result.Action.Edits[0].After != "  "+o.Replacement+"\n" || result.Action.Edits[0].Before != strings.SplitAfter(src, "\n")[o.Line-1] {
			t.Fatal(result)
		}
	}
	// The underlying source can fit while adding line numbers pushes
	// the last statement past the model's limit.
	padded := strings.Replace(src, "  return Math.round", strings.Repeat("\n", 1000)+"  return Math.round", 1)
	clipped := j
	clipped.Snapshot.Files = map[string]string{path: padded}
	supplyRead(&clipped, path, padded)
	if visible := repairOptions(clipped); len(visible) != 1 || visible[0].Replacement != expected[0] {
		t.Fatal("repair refers to a clipped line", visible)
	}
	j.Artifacts = []core.Artifact{{Kind: "patch", Edits: decode(2).Action.Edits}}
	if next := repairOptions(j); len(next) != 3 || next[1].Replacement != expected[2] {
		t.Fatal(next)
	}
	for i, deny := range []func(*core.Job){
		func(v *core.Job) { v.Task.Grant.Read = false },
		func(v *core.Job) { v.Task.Grant.Edit = false },
		func(v *core.Job) { v.Task.Role = "lead" },
		func(v *core.Job) { v.Mission.Checks = nil },
		func(v *core.Job) { v.Checks = &project.FunctionChecks{} },
		func(v *core.Job) { v.Task.History = nil },
	} {
		c := j
		deny(&c)
		if len(repairOptions(c)) > 0 {
			t.Fatal(i)
		}
	}
}

func TestDeviceTeamChallenge(t *testing.T) {
	j := deviceJob()
	j.Mission.Forum = true
	j.Mission.Topic = "thread_one"
	j.Task = core.Task{ID: "analyst", ObservedFirst: true, Turn: 2, Role: "analyst", Goal: "Measure", Grant: core.Grant{Read: true, Forum: true}, History: []string{"File sample.csv\ncount\n2"}}
	for i := range 6 {
		j.Posts = append(j.Posts, core.Post{ID: fmt.Sprint("post_", i), Thread: "thread_one", Author: "someone", Intent: "finding", Text: "Measured counts"})
	}
	j.Posts[1].Thread = "elsewhere"
	j.Posts[2].Author = j.Task.ID
	_, opts, err := devicePrompt(j)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 7 {
		action := fmt.Sprintf(`{"kind":"post","post":"post_%d","intent":"challenge","text":"Which population was measured?"}`, i)
		if allowedAction(opts, action) != (i >= 3 && i <= 5) {
			t.Errorf("unexpected access to post %d", i)
		}
	}
	if allowedAction(opts, `{"kind":"post","intent":"challenge","text":"no cited target"}`) {
		t.Fatal("omitted available challenge target")
	}
}

func TestDeviceFirstObservation(t *testing.T) {
	j := deviceJob()
	j.Mission.Forum = true
	j.Mission.Topic = "team"
	j.Task = core.Task{ID: "first", Role: "researcher", Grant: core.Grant{Read: true, Forum: true}}
	_, options, err := devicePrompt(j)
	if err != nil || len(options) != 1 || !allowedAction(options, fmt.Sprintf(`{"kind":"read","path":%q}`, fixture.File)) {
		t.Fatal("trace implementation first", options, err)
	}
	j.Task.Turn = 1
	supplyRead(&j, fixture.File, j.Snapshot.Files[fixture.File])
	_, options, err = devicePrompt(j)
	if err != nil || len(options) != 1 || !allowedAction(options, `{"kind":"post","intent":"finding","text":"Three cases fail."}`) || allowedAction(options, `{"kind":"post","intent":"challenge","text":"Three cases fail."}`) {
		t.Fatal("first turn after reading", options, err)
	}
	for _, change := range []func(*core.Job){
		func(c *core.Job) { c.Posts = []core.Post{{Thread: "team", Text: "Earlier conclusion"}} },
		func(c *core.Job) { c.Messages = []core.Message{{Text: "Earlier conclusion"}} },
		func(c *core.Job) { c.Artifacts = []core.Artifact{{Kind: "baseline", Body: "Earlier conclusion"}} },
	} {
		x := j
		change(&x)
		if _, _, err := devicePrompt(x); err == nil {
			t.Fatal("unapproved context")
		}
	}
	j.Task.ObservedFirst = true
	j.Task.FollowedUp = true
	j.Posts = []core.Post{{Thread: "team", Author: "second", ID: "post_two", Text: "A different perspective."}}
	_, options, err = devicePrompt(j)
	if err != nil || len(options) != 1 || !allowedAction(options, `{"kind":"report","text":"A small sample."}`) {
		t.Fatal("debate loop", options, err)
	}
}

func TestFullDeviceMeasurements(t *testing.T) {
	j := deviceJob()
	j.Mission.Deliverable = "report"
	j.Mission.Snapshot = "src_measured"
	j.Snapshot.ID = j.Mission.Snapshot
	j.Task = core.Task{Role: "lead", Grant: core.Grant{Plan: true, Read: true, Forum: true}, History: []string{"File source.md\n" + strings.Repeat("x", 4200)}}
	j.Children = []core.Task{{Role: "analyst", State: "accepted"}}
	j.Snapshot.Files = map[string]string{}
	for i := range 80 {
		j.Snapshot.Files[fmt.Sprintf("src/%s%d.js", strings.Repeat("x", 40), i)] = "x"
	}
	j.Snapshot.Brief = strings.Repeat("x", 1800)
	j.Artifacts = nil
	for i := range 4 {
		raw := project.Measurement{Name: fmt.Sprintf("Series %d", i), Group: "route", Successes: "activated", Trials: "eligible", CSV: "route,activated,eligible\n"}
		for k := range 12 {
			raw.CSV += fmt.Sprintf("%d-%d-%s,%d,1000\n", i, k, strings.Repeat("x", 40), k)
		}
		sub := project.Submission{Snapshot: j.Snapshot, Measurements: []project.Measurement{raw}}
		rates, err := sub.Prepare()
		if err != nil {
			t.Fatal(err)
		}
		j.Artifacts = append(j.Artifacts, core.Artifact{Title: raw.Name, Author: "ensemble-system", Base: rates[0].Digest, Body: rates[0].Summary(), Baseline: &rates[0], Kind: "baseline", ID: fmt.Sprint("measure_", i)})
	}
	for range 8 {
		j.Artifacts = append(j.Artifacts, core.Artifact{Kind: "finding", Body: strings.Repeat("x", 550)})
	}
	body, opts, err := devicePrompt(j)
	if err != nil || !allowedAction(opts, `{"kind":"deliver","measure":"rate_4"}`) || allowedAction(opts, `{"kind":"deliver","measure":"rate_5"}`) {
		t.Fatal("missing or unexpected table", err)
	}
	var req struct{ Messages []struct{ Content string } }
	if err := json.Unmarshal(body, &req); err != nil || len(req.Messages) != 2 {
		t.Fatal("invalid request", err)
	}
	var input struct{ VerifiedMeasurements []struct{ Body string } }
	if err := json.Unmarshal([]byte(req.Messages[1].Content), &input); err != nil || len(input.VerifiedMeasurements) != 4 {
		t.Fatal("missing tables", err)
	}
	for i, item := range input.VerifiedMeasurements {
		if item.Body != j.Artifacts[i].Body && item.Body != j.Artifacts[i].RankedMeasurement() {
			t.Fatal("partial table", i)
		}
	}
}

func TestDeviceAssumptionOnFirstChange(t *testing.T) {
	j := deviceJob()
	j.Task = core.Task{Role: "lead", Grant: core.Grant{Plan: true, Read: true, Delegate: []string{"analyst", "researcher", "reviewer", "coordinator", "builder"}}}
	prompt, options, err := devicePrompt(j)
	if err != nil || !strings.Contains(string(prompt), "tentative cause") {
		t.Fatal("missing instructions", err)
	}
	fields := map[string]any{"kind": "fork", "text": "Measure the return path.", "team": []map[string]string{{"name": "Rates", "role": "analyst", "goal": "Measure activation."}}}
	good := map[string]string{"premise": "A login may drop the invitation.", "alternative": "Some links are expired.", "check": "Compare a valid and expired link."}
	fields["assumption"] = good
	check := func(want bool) {
		raw, err := json.Marshal(fields)
		if err != nil || allowedAction(options, string(raw)) != want {
			t.Fatal("wrong shape", string(raw), err)
		}
	}
	check(true)
	good["request"] = "publish"
	check(false)
	delete(good, "request")
	good["premise"] = strings.Repeat("x", 281)
	check(false)
	delete(fields, "assumption")
	check(false)

	// A plan offered after research is where the first guess can change.
	j.Children = []core.Task{{Role: "analyst", State: "accepted"}}
	prompt, options, err = devicePrompt(j)
	if err != nil || !strings.Contains(string(prompt), "Revise the assumption") || strings.Count(string(prompt), "Trace the input back to its source to check for bad data.") != 2 {
		t.Fatal("missing updated assignment", err)
	}
	fields["team"] = []map[string]string{{"name": "Repair", "role": "builder", "goal": "Preserve the invitation."}}
	check(false)
	good["premise"] = "One branch after sign-in loses the link."
	fields["assumption"] = good
	check(false)
	good["alternative"] = "Trace the input back to its source to check for bad data."
	check(true)

	j.Task.Role = "coordinator"
	j.Children = nil
	_, options, err = devicePrompt(j)
	if err != nil {
		t.Fatal(err)
	}
	check(false)
	delete(fields, "assumption")
	check(true)
}
