package core

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/eoisa/ensemble/internal/project"
)

func TestMeasurementIsolation(t *testing.T) {
	s := database(t)
	p, q := seed(t, s), seed(t, s)
	const marker = "ONLY_IN_TRANSIENT_DATASET"
	in := project.Submission{Snapshot: project.Snapshot{Name: "Signup samples", Files: map[string]string{"readme.txt": "First day activation"}},
		Measurements: []project.Measurement{{Name: "Signup rate", Group: "source", Successes: "events", Trials: "visits",
			CSV: "source,sample,events,visits\nDirect," + marker + ",8,10\nSearch,other,63,90\nDirect,later,36,90\nSearch,last,4,10\n"}}}
	denied := s.Write(t.Context(), Principal{p.Scope, "sam"}, func(tx *Tx) error { _, err := tx.ImportSubmission(in); return err })
	if !errors.Is(denied, ErrDenied) {
		t.Fatal("member could submit data")
	}
	var source, mission string
	mustWrite(t, s, p, func(tx *Tx) error {
		src, err := tx.Command("one-import", "import", in, func() (Receipt, error) { return tx.ImportSubmission(in) })
		if err != nil {
			return err
		}
		source = src.ID
		r, err := tx.Create(NewMission{Mode: Connected, Snapshot: src.ID, Goal: "Compare the channels", Binding: "bound", Deliverable: "report"})
		mission = r.ID
		return err
	})
	if err := s.View(t.Context(), q, func(tx *Tx) error { _, err := tx.Snapshot(source); return err }); !errors.Is(err, ErrMissing) {
		t.Fatal("cross-workspace data")
	}
	j := take(t, s, p, 1)
	if len(j.Artifacts) != 1 || j.Artifacts[0].Author != "ensemble-system" || j.Artifacts[0].Baseline == nil || j.Artifacts[0].Baseline.Rates[0].Percent != "67.00%" || j.Artifacts[0].Baseline.Digest != Digest([]byte(in.Measurements[0].CSV)) {
		t.Fatal(j.Artifacts)
	}
	b, err := json.Marshal(j)
	if err != nil || strings.Contains(string(b), marker) {
		t.Fatal("raw data in job", err)
	}
	if err = s.View(t.Context(), p, func(tx *Tx) error {
		src := tx.Sources()
		if len(src) != 2 || src[1].Measurements != 1 || src[1].ID != source {
			t.Fatal("missing source count", src)
		}
		x, err := tx.Inputs(j.Task.Attempt)
		if err != nil || len(x.Artifacts) != 1 || x.Artifacts[0] != j.Artifacts[0].ID {
			t.Fatal("missing provenance", x.Artifacts, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	complete(t, s, j, Action{Kind: "note", Text: "I have checked the baseline."}, 1)
	mustWrite(t, s, p, func(tx *Tx) error {
		tx.artifact(j.Mission, j.Task, Artifact{Kind: "finding", Title: "Opinion", Body: "67/100 again"})
		return tx.failure
	})
	mustWrite(t, s, p, func(tx *Tx) error {
		_, err := tx.Ask(mission, Question{Revision: 1, Text: "What are the measured rates?"})
		return err
	})
	d := inspect(t, s, p, mission)
	answer := d.Messages[len(d.Messages)-1]
	if answer.Kind != "answer" || strings.Count(answer.Text, "67/100") != 1 || strings.Contains(answer.Text, "verdict") || len(answer.Evidence) != 1 || answer.Evidence[0] != j.Artifacts[0].ID {
		t.Fatal(answer)
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		_, err := tx.Ask(mission, Question{Revision: 1, Text: "Which is the lowest?"})
		return err
	})
	d = inspect(t, s, p, mission)
	answer = d.Messages[len(d.Messages)-1]
	if answer.Kind != "answer" || !strings.Contains(answer.Text, "Highest is Search at 67.00% (67/100). Lowest is Direct at 44.00% (44/100).") || len(answer.Evidence) != 1 {
		t.Fatal(answer)
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		_, err := tx.CommandMission(mission, Control{Action: "steer", Revision: 1, Generation: 1, Text: "Compare the best and worst performing channels."})
		return err
	})
	d = inspect(t, s, p, mission)
	if d.Mission.Revision != 2 || len(d.Artifacts) == 0 || d.Artifacts[len(d.Artifacts)-1].Revision != 2 || d.Artifacts[len(d.Artifacts)-1].Baseline == nil {
		t.Fatal("no current evidence", d.Mission, d.Artifacts)
	}
	if err = s.View(t.Context(), p, func(tx *Tx) error {
		for _, table := range []string{"snapshots", "messages", "artifacts", "events", "tasks", "exposures", "receipts", "missions", "expenses"} {
			var raw bool
			tx.read("SELECT EXISTS(SELECT 1 FROM ensemble."+table+" AS r WHERE position($1 in row_to_json(r)::text)>0)", &raw, marker)
			if raw {
				t.Fatal("raw dataset row persisted in", table)
			}
		}
		return tx.failure
	}); err != nil {
		t.Fatal(err)
	}
}

func TestPinnedMeasurementAfterManyReports(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	mustWrite(t, s, p, func(tx *Tx) error {
		src, err := tx.ImportSubmission(project.Submission{Snapshot: project.Snapshot{Name: "Example", Files: map[string]string{"x": "text"}},
			Measurements: []project.Measurement{{Name: "Rate", Group: "g", Trials: "n", Successes: "k", CSV: "g,k,n\nA,1,2"}}})
		if err != nil {
			return err
		}
		_, err = tx.Create(NewMission{Mode: Connected, Snapshot: src.ID, Goal: "Compare with the independent review.", Deliverable: "report"})
		return err
	})
	first := take(t, s, p, 1)
	mustWrite(t, s, p, func(tx *Tx) error {
		for range 38 {
			tx.artifact(first.Mission, first.Task, Artifact{Kind: "finding", Title: "Opinion", Body: "Check me"})
		}
		return tx.failure
	})
	complete(t, s, first, Action{Kind: "fork", Team: []Assignment{{"Check", "reviewer", "independent review"}}}, 1)
	review := take(t, s, p, 1)
	if len(review.Artifacts) > 0 || len(review.Snapshot.Files) != 1 {
		t.Fatal("unexpected reviewer evidence")
	}
	complete(t, s, review, Action{Kind: "report", Text: "No measured results in my input."}, 1)
	j := take(t, s, p, 1)
	if len(j.Artifacts) != 33 || j.Artifacts[32].ID != first.Artifacts[0].ID {
		t.Fatal("lost pinned evidence", len(j.Artifacts))
	}
}

func TestRankedMeasurement(t *testing.T) {
	for _, tc := range []struct{ csv, expected string }{
		{"A,1,3", "A at 33.33% (1/3). One group is available."},
		{"A,1,3\nB,2,6", "All 2 groups tie at 33.33%."},
		{"A,999999,1000000\nB,1,1", "Highest is B at 100.00% (1/1). Lowest is A at 100.00% (999999/1000000)."},
		{"A,1,2\nB,0,1\nC,2,4\nD,0,3\nE,1,5", "Highest is A, C tied at 50.00%. Lowest is B, D tied at 0.00%."},
	} {
		sub := project.Submission{Snapshot: project.Snapshot{Name: "Example", Files: map[string]string{"a.md": "Example"}}, Measurements: []project.Measurement{{Name: "Signup", Group: "g", Trials: "n", Successes: "k", CSV: "g,k,n\n" + tc.csv + "\n"}}}
		out, err := sub.Prepare()
		if err != nil {
			t.Fatal(err)
		}
		b := out[0]
		a := Artifact{Kind: "baseline", Base: b.Digest, Author: "ensemble-system", Baseline: &b, Body: b.Summary()}
		if got := a.RankedMeasurement(); !strings.HasPrefix(got, a.Body+"\n") || !strings.Contains(got, tc.expected) {
			t.Fatal(got)
		}
		for _, change := range []func(*Artifact){
			func(x *Artifact) { x.Kind = "finding" }, func(x *Artifact) { x.Author = "agent" }, func(x *Artifact) { x.Body = "fabricated" }, func(x *Artifact) { x.Base = "other" }, func(x *Artifact) { x.Baseline = nil },
		} {
			copy := a
			change(&copy)
			if copy.RankedMeasurement() != copy.Body {
				t.Fatal("enriched inconsistent evidence")
			}
		}
	}
}
