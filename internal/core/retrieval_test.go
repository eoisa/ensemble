package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/eoisa/isa-harness/internal/project"
)

func TestRetrievalThroughPersistentAttempts(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	const file = "src/big.ts"
	original := strings.Repeat("x", 8191) + "🪐" + strings.Repeat("top\n", 1750) + "literal.+pattern"
	snap := project.Snapshot{Name: "Project", Brief: "Preserve account checks.", Files: map[string]string{file: original, "src/other.ts": "sibling", "tests/rule.ts": "protected"}}
	var id string
	mustWrite(t, s, p, func(tx *Tx) error {
		source, err := tx.Import(snap)
		if err != nil {
			return err
		}
		r, err := tx.Create(NewMission{Mode: Connected, Snapshot: source.ID, Goal: "Inspect product", Budget: Micro, Binding: "w", Roles: []string{"lead", "builder"}, Editable: []string{file}, Deliverable: "change"})
		id = r.ID
		return err
	})
	lead := take(t, s, p, 1)
	if !slices.Equal(lead.Task.Grant.Delegate, []string{"builder"}) {
		t.Fatal("unconfigured role granted")
	}
	complete(t, s, lead, Action{Kind: "fork", Team: []Assignment{{"Repair", "builder", "find and fix the matching source"}}}, 1)
	run := func(a Action) Job {
		j := take(t, s, p, 1)
		if j.Task.Role != "builder" {
			t.Fatal("expected same task", j.Task.Role)
		}
		complete(t, s, j, a, 1)
		return j
	}
	run(Action{Kind: "files"})
	got := run(Action{Kind: "find", Query: "literal.+"})
	if !strings.Contains(got.Task.Reads[0].Body, file+" [editable]") || strings.Count(got.Task.Reads[0].Body, "[editable]") != 1 {
		t.Fatal("too many writable paths")
	}
	got = run(Action{Kind: "read", Path: file})
	if !strings.Contains(got.Task.Reads[1].Body, fmt.Sprintf("%s @ byte %d", file, strings.Index(original, "literal.+"))) {
		t.Fatal("wrong search result", got.Task.Reads[1].Body)
	}
	got = run(Action{Kind: "read", Path: file, Offset: 8191})
	first := got.Task.Reads[2]
	if first.Bytes != 8191 || !first.More || !utf8.ValidString(first.Body) {
		t.Fatal("bad rune boundary", first.Bytes)
	}
	got = run(Action{Kind: "brief"})
	if first.Body+got.Task.Reads[3].Body != original || got.Task.Reads[3].More {
		t.Fatal("lost file bytes")
	}
	current := take(t, s, p, 1)
	if current.Task.Reads[4].Body != snap.Brief {
		t.Fatal("wrong brief")
	}
	if err := s.View(t.Context(), p, func(tx *Tx) error {
		r, err := tx.Inputs(current.Task.Attempt)
		if err != nil {
			return err
		}
		raw, _ := json.Marshal(r)
		if len(r.Reads) != 5 || r.Reads[2].Digest != Digest([]byte(first.Body)) || strings.Contains(string(raw), "literal.+") || strings.Contains(string(raw), "🪐") {
			t.Fatal("bad receipt or raw disclosure")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	d := inspect(t, s, p, id)
	for _, task := range d.Tasks {
		if len(task.Reads) != 0 {
			t.Fatal("tool content leaked to task list")
		}
	}
	tamper := current
	tamper.Task.Reads = slices.Clone(current.Task.Reads)
	tamper.Task.Reads[1].Body = "different"
	if err := s.Renew(t.Context(), tamper); !errors.Is(err, ErrStale) {
		t.Fatal("edited read result renewed", err)
	}
	complete(t, s, current, Action{Kind: "patch", Edits: []project.Edit{{Path: "src/other.ts", Before: "sibling", After: "changed"}}}, 1)
	d = inspect(t, s, p, id)
	if d.Mission.State != "blocked" || len(d.Artifacts) > 0 {
		t.Fatal("path restriction did not hold")
	}
}

func TestRetrievalCannotCrossAssignmentBoundary(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := makeMission(t, s, p, 100, false)
	other := makeMission(t, s, p, 100, false)
	mustWrite(t, s, p, func(tx *Tx) error {
		m, err := tx.Mission(id)
		if err != nil {
			return err
		}
		m.Mode = Connected
		x := Task{ID: ID("task"), Mission: m.ID, Revision: m.Revision, Attempt: ID("attempt"), Role: "analyst", Grant: grant("analyst", false)}
		foreign, _ := tx.Mission(other)
		foreignArtifact := tx.artifact(foreign, x, Artifact{Kind: "finding", Body: "unrelated"})
		for i := 0; i < 34; i++ {
			tx.artifact(m, x, Artifact{Kind: "finding", Title: fmt.Sprint("sample", i), Body: "owned result"})
		}
		if err := tx.retrieve(m, &x, Action{Kind: "catalog"}); err != nil {
			return err
		}
		r := x.Reads[0]
		if !r.More || len(r.Listed) != 8 || strings.Contains(r.Body, "owned result") {
			t.Fatal("catalog payload")
		}
		if err := tx.retrieve(m, &x, Action{Kind: "evidence", Artifact: r.Listed[0], Offset: 6}); err != nil || x.Reads[1].Body != "result" {
			t.Fatal("requested evidence page", err)
		}
		before := len(x.Reads)
		for _, invalid := range []Action{
			{Kind: "evidence", Artifact: foreignArtifact.ID}, {Kind: "evidence", Artifact: "missing"},
			{Kind: "read", Path: "../outside"}, {Kind: "read", Path: "events.csv", Offset: -1},
			{Kind: "read", Path: "events.csv", Offset: 99999}, {Kind: "brief", Query: "other"}, {Kind: "find", Query: ""},
		} {
			if err := tx.retrieve(m, &x, invalid); err == nil {
				t.Fatal("invalid request accepted", invalid)
			}
		}
		old := m
		old.Revision++
		if err := tx.retrieve(old, &x, Action{Kind: "evidence", Artifact: r.Listed[0]}); err == nil {
			t.Fatal("retained superseded data")
		}
		for _, role := range []string{"reviewer", "verifier"} {
			x.Role = role
			for _, a := range []Action{{Kind: "catalog"}, {Kind: "evidence", Artifact: r.Listed[0]}} {
				if err := tx.retrieve(m, &x, a); !errors.Is(err, ErrDenied) {
					t.Fatal("reviewer retrieved peer results", err)
				}
			}
		}
		if len(x.Reads) != before {
			t.Fatal("unauthorized result persisted")
		}
		return tx.failure
	})
}
