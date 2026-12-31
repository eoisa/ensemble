package providers

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/fixture"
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

func TestNumberedFileReceipt(t *testing.T) {
	j := deviceJob()
	j.Task.History = []string{"File " + fixture.File + "\n" + j.Snapshot.Files[fixture.File]}
	// Identical model notes have no retrieval receipt.
	if hasRead(j.Task, fixture.File) {
		t.Fatal("note became a read")
	}
	body, opts, err := devicePrompt(j)
	if err != nil || strings.Contains(string(body), "numberedLines") || !allowedAction(opts, `{"kind":"read","path":"src/invite.js"}`) {
		t.Fatal("fabricated observation", err)
	}
	cases := []struct {
		source          string
		bytes, complete int
	}{
		{"abc", 3, 1}, {"a\r\nb\n", 5, 3}, {"one\ntwo\nthree", 13, 3},
		{strings.Repeat("x", 4197) + "🌗\n", 4197, 0},
		{strings.Repeat("x", 4197) + "\nz\n", 4198, 1},
		{strings.Repeat("x", 4198) + "\n", 4198, 0},
		{"|123|x\n💡", 11, 2},
	}
	for _, tc := range cases {
		_, shown, full := numberedFile(tc.source)
		if shown != tc.bytes || full != tc.complete {
			t.Fatal("line boundaries", len(tc.source), shown, full)
		}
	}
	code := strings.Repeat("x", 4197) + "🌗\n"
	j.Snapshot.Files[fixture.File] = code
	supplyRead(&j, fixture.File, code)
	numbered, n, _ := numberedFile(code)
	observation, _ := json.Marshal(schema{"file": fixture.File, "numberedLines": numbered})
	parts := fileRanges(j, nil, []json.RawMessage{observation})
	if len(parts) != 1 || parts[0].Bytes != 4197 || parts[0].Digest != core.Digest([]byte(code[:n])) {
		t.Fatal("numbered source coverage", parts)
	}
	if len(fileRanges(j, nil, nil)) != 0 {
		t.Fatal("omitted file counted")
	}
	j.Task.Reads[0].Digest = core.Digest(nil)
	if hasRead(j.Task, fixture.File) || len(fileRanges(j, nil, []json.RawMessage{observation})) != 0 {
		t.Fatal("receipt mismatch")
	}
	j = deviceJob()
	supplyRead(&j, fixture.File, j.Snapshot.Files[fixture.File])
	body, _, err = devicePrompt(j)
	var record *core.ModelRequest
	if err != nil || !approveBody(j, body, func(r *core.ModelRequest) error { record = r; return nil }) || len(record.Files) != 1 || record.Files[0].Bytes != len(j.Snapshot.Files[fixture.File]) {
		t.Fatal("request did not include complete small source", record, err)
	}
}

func TestDuplicateAndOmittedFilePages(t *testing.T) {
	j := largeJob()
	raw := "internal source bytes 💡"
	r := core.ReadResult{ReadReceipt: core.ReadReceipt{Turn: 1, Kind: "read", Path: "x", Bytes: len(raw), Size: len(raw), Digest: core.Digest([]byte(raw))}, Body: raw}
	j.Task.Reads = []core.ReadResult{r, r}
	j.Task.Reads[1].Turn = 2
	line := fileObservation(r, raw[:8])
	if len(fileRanges(j, []string{"x", raw, strings.Replace(line, "internal", "external", 1)}, nil)) != 0 {
		t.Fatal("malformed history")
	}
	parts := fileRanges(j, []string{line}, nil)
	if len(parts) != 1 || parts[0].Turn != 2 || parts[0].Bytes != 8 {
		t.Fatal("counted one page twice", parts)
	}
}

func TestObservedInputsOnlyFromCompleteTeamEvidence(t *testing.T) {
	j := deviceJob()
	j.Mission.ID = "mission"
	j.Mission.Revision = 1
	j.Task = core.Task{Role: "lead", Provider: "local/" + core.DeviceModel, Grant: core.Grant{Read: true, Plan: true, Delegate: []string{"analyst", "builder"}}}
	baseline := func(id, path string) core.Artifact {
		return core.Artifact{ID: id, Task: "task", Author: "worker", Mission: j.Mission.ID, Revision: 1, Kind: "baseline", Paths: []string{path}, Title: "Measured baseline · " + path, Body: fixture.Observe(j.Snapshot, path)}
	}
	a, b := baseline("a", "events.csv"), baseline("b", fixture.File)
	j.Artifacts = []core.Artifact{a, baseline("another", "events.csv"), b}
	body, _, err := devicePrompt(j)
	if err != nil {
		t.Fatal(err)
	}
	capture := func(b []byte) []core.ObservationInput {
		var x []core.ObservationInput
		if !approveBody(j, b, func(r *core.ModelRequest) error { x = r.Observations; return nil }) {
			t.Fatal("request denied")
		}
		return x
	}
	got := capture(body)
	if len(got) != 2 || got[0].Artifact != "a" || got[1].Artifact != "b" || got[1].Digest != core.Digest([]byte(b.Body)) || got[0].Bytes != len(a.Body) {
		t.Fatal(got)
	}
	type item map[string]any
	text := func(data item) []byte {
		v, err := json.Marshal(data)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	input := item{"history": []string{b.Body}, "teamEvidence": []item{
		{"kind": "baseline", "title": a.Title, "body": a.Body[:30] + core.ExcerptSuffix},
		{"kind": "finding", "title": b.Title, "body": b.Body},
		{"kind": "baseline", "title": a.Title, "body": b.Body},
	}}
	payload := item{"model": core.DeviceModel, "messages": []item{{"role": "system", "content": "Review"}, {"role": "user", "content": string(text(input))}}}
	if v := capture(text(payload)); len(v) != 0 {
		t.Fatal("credited a partial, invented or relabeled observation", v)
	}
	j.Mission.Deliverable = "report"
	special, _, err := measurementPrompt(j.Mission.Goal, j.Artifacts, core.CheckOptions(j.Mission, j.Artifacts))
	if err != nil {
		t.Fatal(err)
	}
	if v := capture(special); len(v) != 2 || v[0] != got[0] || v[1] != got[1] {
		t.Fatal("missing positional pair", v)
	}
	edited := strings.Replace(string(special), j.Mission.Goal, "Another assignment", 1)
	if v := capture([]byte(edited)); len(v) != 0 {
		t.Fatal("unrecognized prompt received positional credit", v)
	}
	input = item{"verifiedMeasurements": []item{{"kind": "baseline", "title": b.Title, "body": b.Body}}}
	payload["messages"] = []item{{"role": "system", "content": "Review"}, {"role": "user", "content": string(text(input))}}
	if v := capture(text(payload)); len(v) != 1 || v[0] != got[1] {
		t.Fatal(v)
	}
}
