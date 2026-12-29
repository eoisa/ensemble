package providers

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/fixture"
	"github.com/eoisa/isa-harness/internal/project"
)

func deviceJob() core.Job {
	return core.Job{
		Scope:    core.Scope{Tenant: "test", Space: "product"},
		Mission:  core.Mission{Mode: core.Local, LocalModel: core.DeviceModel, Goal: "Improve onboarding", Deliverable: "change", Snapshot: fixture.Source().ID},
		Task:     core.Task{Role: "builder", Provider: "local/" + core.DeviceModel, Grant: core.Grant{Read: true, Edit: true}},
		Snapshot: fixture.Source(),
	}
}

func TestDeviceUsesPrivateSocketOnly(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "isa-")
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
			io.WriteString(w, `{"data":[{"id":"isa-qwen3-4b"}]}`)
		case "/v1/chat/completions":
			var body map[string]any
			if json.NewDecoder(r.Body).Decode(&body) != nil || body["tools"] != nil || body["model"] != core.DeviceModel || body["response_format"] == nil {
				t.Error("bad request")
			}
			io.WriteString(w, `{"model":"isa-qwen3-4b","id":"receipt_1","usage":{"prompt_tokens":250,"completion_tokens":12},"choices":[{"finish_reason":"stop","message":{"content":"{\"kind\":\"read\",\"path\":\"src/invite.js\"}"}}]}`)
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
	out := g.Perform(t.Context(), j)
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
		if g.Perform(t.Context(), copy).Failure == "" {
			t.Fatal("unapproved model access")
		}
	}
	g.Config.Demo = false
	if g.Perform(t.Context(), j).Failure == "" || calls.Load() != 2 {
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
	j.Task.History = []string{"File " + fixture.File + "\n" + j.Snapshot.Files[fixture.File]}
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
	j.Task.History = []string{"File " + fixture.File + "\n" + j.Snapshot.Files[fixture.File]}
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
	j.Artifacts = []core.Artifact{{Kind: "baseline", Title: "Measured baseline · events.csv"}}
	_, opts, err := devicePrompt(j)
	if err != nil {
		t.Fatal(err)
	}
	read := `{"kind":"read","path":"src/invite.js"}`
	finish := `{"kind":"deliver","text":"Here is the report"}`
	if !allowedAction(opts, read) || allowedAction(opts, finish) {
		t.Fatal("missing source was skipped")
	}
	j.Artifacts = append(j.Artifacts, core.Artifact{Kind: "baseline", Title: "Measured baseline · " + fixture.File})
	_, opts, err = devicePrompt(j)
	if err != nil || allowedAction(opts, read) || !allowedAction(opts, finish) {
		t.Fatal("report cannot finish after observations", err)
	}
}
