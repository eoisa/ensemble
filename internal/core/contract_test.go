package core

import (
	"errors"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/project"
)

func TestContractSource(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	ctx := t.Context()
	sub := project.Submission{
		Snapshot:     project.Snapshot{Name: "Example", Base: strings.Repeat("a", 40), Brief: "Preserve valid links", Files: map[string]string{"app.js": "function valid(x){\n  return x > 0;\n}\n"}},
		Measurements: []project.Measurement{{Name: "First visit", Group: "step", Successes: "hits", Trials: "visits", CSV: "step,hits,visits\nJoin,1,5\nContinue,2,5\n"}},
	}
	values, err := sub.Prepare()
	if err != nil {
		t.Fatal(err)
	}
	approval := project.ReviewHash(sub.Snapshot, project.CheckInfo{}, values)
	var valid string
	if err = s.Write(ctx, p, func(tx *Tx) error {
		r, e := tx.ImportSubmission(sub)
		if e != nil {
			return e
		}
		input := NewMission{Mode: Connected, Deliverable: "change", Binding: "bound", Roles: []string{"lead", "builder"}, Snapshot: r.ID, Goal: "Improve onboarding", SourceReview: approval}
		for i, change := range []func(*NewMission){
			func(m *NewMission) { m.SourceReview = "" },
			func(m *NewMission) { m.Binding = "" },
			func(m *NewMission) { m.Deliverable = "" },
			func(m *NewMission) { m.Mode = Local },
			func(m *NewMission) { m.Publish = true },
			func(m *NewMission) { m.Publish = true; m.Editable = []string{"wrong.js"} },
			func(m *NewMission) { m.Editable = []string{"app.js", "other.js"} },
		} {
			m := input
			m.DetachedPair = true
			change(&m)
			if _, err := tx.Create(m); !errors.Is(err, ErrDenied) {
				t.Fatalf("unbound pair %d returned %v", i, err)
			}
		}
		bad := sub.Snapshot
		bad.Brief += " and export records"
		for _, review := range []string{strings.Repeat("0", 64), project.ReviewHash(sub.Snapshot, project.CheckInfo{}, nil), project.ReviewHash(bad, project.CheckInfo{}, values)} {
			other := input
			other.SourceReview = review
			if _, err := tx.Create(other); !errors.Is(err, ErrDenied) {
				t.Fatalf("different input accepted: %v", err)
			}
		}
		if len(tx.Missions()) != 0 {
			t.Fatal("mismatch created work")
		}
		started, e := tx.Create(input)
		valid = started.ID
		return e
	}); err != nil {
		t.Fatal(err)
	}
	if err = s.View(ctx, p, func(tx *Tx) error {
		m, e := tx.Mission(valid)
		if m.DetachedPair || m.SourceReview != approval || m.Checks != nil || m.Held != 0 || m.Spent != 0 || len(tx.Missions()) != 1 {
			t.Fatal("missing bound source")
		}
		return e
	}); err != nil {
		t.Fatal(err)
	}
}
