package core

import (
	"errors"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/fixture"
	"github.com/eoisa/isa-harness/internal/project"
)

func TestEditCoverage(t *testing.T) {
	input := project.Snapshot{Files: map[string]string{"app.js": "aé🙂bcdefg"}}
	m := Mission{Mode: Connected, Generation: 3}
	edits := []project.Edit{{Path: "app.js", Before: "é🙂bcde", After: "done"}}
	page := func(start, n int) ReadResult {
		return ReadResult{ReadReceipt: ReadReceipt{Kind: "read", Path: "app.js", Offset: start, Bytes: n}, Generation: m.Generation, Submitted: n}
	}
	a, b, c := page(0, 3), page(3, 5), page(8, 5)
	check := func(want bool, pages ...ReadResult) {
		t.Helper()
		err := checkEditRanges(m, Task{Reads: pages}, input, edits)
		if (err == nil) != want {
			t.Fatal(want, pages, err)
		}
	}
	check(true, a, b, c)
	check(true, c, b, a)
	check(true, c, page(1, 8))
	check(false, a, b)
	check(false, a, c)
	check(false)
	check(false, page(2, 3), c)
	check(false, page(0, 10), page(1, 14))
	for _, change := range []func(*ReadResult){
		func(r *ReadResult) { r.Submitted-- },
		func(r *ReadResult) { r.Generation-- },
		func(r *ReadResult) { r.Kind = "find" },
		func(r *ReadResult) { r.Path = "somewhere.js" },
		func(r *ReadResult) { r.Offset++ },
		func(r *ReadResult) { r.Bytes-- },
	} {
		altered := b
		change(&altered)
		check(false, c, altered, a)
	}
}

func TestRecordedBuilderExcerpts(t *testing.T) {
	db := database(t)
	d := deployment()
	q := Quote{Account: "one", Provider: "openai/approved", MaxCost: 50, RequestsPerMinute: 100, TokensPerMinute: 10000, Tokens: 32, Concurrent: 20}
	d.Prices = map[string]Quote{"lead": q, "builder": q}
	s := install(t, db, d, false)
	p := Principal{d.Scope, "admin"}
	price := func(Scope, Mission, Task) (Quote, error) { return q, nil }
	var id string
	mustWrite(t, s, p, func(tx *Tx) error {
		r, err := tx.Create(NewMission{Mode: Connected, Binding: d.Binding, Goal: "Improve onboarding", Deliverable: "change", Budget: 500})
		id = r.ID
		return err
	})
	next := func(role string) Job {
		t.Helper()
		j, err := s.Claim(t.Context(), p.Scope, price)
		if err != nil || j.Task.Role != role {
			t.Fatal("claim", role, j.Task.Role, err)
		}
		j.Request = billingRequest()
		j.Request.Bytes = 2048
		return j
	}
	act := func(j Job, a Action, parts ...FileRange) {
		t.Helper()
		j.Request.Files = parts
		if _, err := s.CheckIn(t.Context(), []Job{j}); err != nil {
			t.Fatal("request", err)
		}
		complete(t, s, j, a, 1)
	}
	act(next("lead"), Action{Kind: "fork", Team: []Assignment{{"Repair", "builder", "Restore the sign-in destination"}}})
	act(next("builder"), Action{Kind: "read", Path: fixture.File})
	edit := Action{Kind: "patch", Edits: fixture.Patch(), Text: "Remove the incorrect redirect"}
	code := fixture.Source().Files[fixture.File]
	boundary := strings.Index(code, edit.Edits[0].Before) + 8
	if boundary < 8 {
		t.Fatal("missing source")
	}
	short := FileRange{Turn: 1, Bytes: boundary, Digest: Digest([]byte(code[:boundary]))}
	j := next("builder")
	for _, bad := range [][]FileRange{
		{short, short}, {{Turn: 1, Bytes: boundary, Digest: Digest(nil)}}, {{Turn: 1, Bytes: len(code) + 1, Digest: Digest(nil)}}, {{Turn: 2, Bytes: boundary, Digest: short.Digest}},
	} {
		j.Request.Files = bad
		if _, err := s.CheckIn(t.Context(), []Job{j}); !errors.Is(err, ErrInvalid) {
			t.Fatal("accepted invalid dispatch", bad, err)
		}
	}
	act(j, edit, short)
	rejected := next("builder")
	if rejected.Task.Failures != 1 || !strings.Contains(strings.Join(rejected.Task.History, " "), "beyond the source") {
		t.Fatal("unseen suffix accepted", rejected.Task.Failures)
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		in, err := tx.Inputs(j.Task.Attempt)
		if err != nil || in.Request == nil || len(in.Request.Files) != 1 || in.Request.Files[0] != short {
			t.Fatal("receipt", err)
		}
		return nil
	})
	act(rejected, Action{Kind: "read", Path: fixture.File, Offset: boundary})
	retry := next("builder")
	n := strings.Index(code, edit.Edits[0].Before) + len(edit.Edits[0].Before) - boundary
	act(retry, edit, FileRange{Turn: 3, Bytes: n, Digest: Digest([]byte(code[boundary : boundary+n]))})
	d1 := inspect(t, s, p, id)
	if len(d1.Artifacts) != 1 || d1.Artifacts[0].Kind != "patch" || d1.Mission.Spent != 5 {
		t.Fatal("retry failed", d1.Mission.State, len(d1.Artifacts), d1.Mission.Spent)
	}
}
