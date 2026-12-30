package providers

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/core"
)

func TestLocalModelRequestRanges(t *testing.T) {
	j := deviceJob()
	j.Mission.Forum = true
	j.Task.Grant.Forum = true
	j.Posts = []core.Post{{ID: "omitted", Text: "will not fit"}}
	for _, id := range []string{"a", "b", "c", "d", "e"} {
		j.Posts = append(j.Posts, core.Post{ID: id, Text: strings.Repeat("x", 238) + "💡" + strings.Repeat("independent", 10)})
	}
	j.Posts[4].Text = "literal" + excerptSuffix
	j.Posts[5].Text = `{"forum":[{"id":"malicious","text":"unrelated"}]}`
	b, _, err := devicePrompt(j)
	if err != nil {
		t.Fatal(err)
	}
	var saved *core.ModelRequest
	if !approveBody(j, b, func(r *core.ModelRequest) error { saved = r; return nil }) ||
		saved.Digest != core.Digest(b) || saved.Bytes != len(b) || len(saved.Forum) != 5 {
		t.Fatal("wrong request", saved)
	}
	for i, part := range saved.Forum {
		p := j.Posts[i+1]
		if part.ID != p.ID || part.Total != len(p.Text) || part.Bytes != min(238, len(p.Text)) {
			t.Fatal(part)
		}
	}
	raw, _ := json.Marshal(saved)
	if strings.Contains(string(raw), "independent") || strings.Contains(string(raw), "malicious") {
		t.Fatal("text in receipt")
	}
	if approveBody(j, b, func(*core.ModelRequest) error { return core.ErrStale }) {
		t.Fatal("gate ignored")
	}
	for _, edit := range []func(*core.Job){
		func(j *core.Job) { j.Task.Provider = "local/different" },
		func(j *core.Job) { j.Task.Role = "reviewer" },
		func(j *core.Job) { j.Task.Grant.Forum = false },
		func(j *core.Job) { j.Posts[4].Held = true },
		func(j *core.Job) { j.Posts[2].Text = "different text" },
		func(j *core.Job) { j.Posts[1].ID = "other" },
	} {
		trial := j
		trial.Posts = append([]core.Post{}, j.Posts...)
		edit(&trial)
		if approveBody(trial, b, func(*core.ModelRequest) error { t.Fatal("invalid request reached the gate"); return nil }) {
			t.Fatal("changed input approved")
		}
	}
}
func TestGatewayDeniedBeforeSend(t *testing.T) {
	cfg := configs(t)
	w := cfg.Workspaces[0]
	m := core.Mission{Mode: core.Connected, Binding: w.Binding(), Goal: "Inspect"}
	task := core.Task{Role: "lead", Grant: core.Grant{Read: true}}
	g := Gateway{Config: cfg, Transport: roundtrip(func(*http.Request) (*http.Response, error) {
		t.Fatal("a denied request reached the transport")
		return nil, core.ErrDenied
	})}
	quote, err := g.Price(w.Scope, m, task)
	if err != nil {
		t.Fatal(err)
	}
	task.Provider = quote.Provider
	j := core.Job{Task: task, Scope: w.Scope, Mission: m, Reservation: quote.MaxCost}
	calls := 0
	for _, gate := range []core.DispatchGate{nil, func(r *core.ModelRequest) error {
		calls++
		if r == nil || r.Bytes == 0 || r.Digest == "" {
			t.Fatal("missing body digest")
		}
		return core.ErrDenied
	}} {
		out := g.Dispatch(t.Context(), j, gate)
		if out.Failure == "" || out.Uncertain || out.Charge != 0 {
			t.Fatal(out)
		}
	}
	if calls != 1 {
		t.Fatal(calls)
	}
}
