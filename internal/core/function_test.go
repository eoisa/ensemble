package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/eoisa/ensemble/internal/project"
)

func TestProtectedFunctionFlow(t *testing.T) {
	protectedFunctionDelivery(t)
}

func protectedFunctionDelivery(t *testing.T) (*Store, Principal, Principal, project.Submission, string) {
	t.Helper()
	s := database(t)
	p := seed(t, s)
	q := seed(t, s)
	data, err := os.ReadFile("../../examples/setup.json")
	if err != nil {
		t.Fatal(err)
	}
	var in project.Submission
	if err := json.Unmarshal(data, &in); err != nil {
		t.Fatal(err)
	}
	const marker = "withheld-expected-response"
	in.Checks.Cases[0].Expect.Value = marker
	info, err := in.Checks.Inspect(in.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	clean := func(v any) {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil || bytes.Contains(b, []byte(marker)) {
			t.Fatal("protected example outside checker", err)
		}
	}
	var src, id string
	mustWrite(t, s, p, func(tx *Tx) error {
		r, err := tx.ImportSubmission(in)
		if err != nil {
			return err
		}
		src = r.ID
		all := tx.Sources()
		clean(all)
		if len(all) != 2 || all[1].ProtectedCases != info.Count {
			t.Fatal(all)
		}
		r, err = tx.Create(NewMission{Snapshot: src, Goal: "Improve setup", LocalModel: DeviceModel, Deliverable: "change", Binding: DeviceBinding(Digest([]byte("checker"))), Forum: true})
		id = r.ID
		return err
	})
	if err := s.View(t.Context(), q, func(tx *Tx) error {
		if _, err := tx.sourceRecord(src); !errors.Is(err, ErrMissing) {
			t.Fatal("other customer read suite", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	take := func() Job {
		t.Helper()
		j, err := s.Claim(t.Context(), p.Scope, func(s Scope, m Mission, x Task) (Quote, error) {
			if x.Role == "verifier" {
				return Quote{Provider: "local/wasi-function-checker"}, nil
			}
			return devicePrice(s, m, x)
		})
		if err != nil {
			t.Fatal(err)
		}
		if j.Mission.Checks == nil || *j.Mission.Checks != info || len(j.Mission.Editable) != 1 || j.Mission.Editable[0] != info.Path {
			t.Fatal("lost suite binding")
		}
		clean(j.Snapshot)
		if j.Task.Role != "verifier" {
			clean(j)
			if j.Checks != nil {
				t.Fatal("checks sent to model")
			}
		}
		return j
	}
	planned := Assumption{Premise: "Setup is probably the wrong file.", Alternative: "The issue is a boundary in setup.", Check: "Compare progress at the boundary."}
	complete(t, s, take(), Action{Kind: "fork", Text: "Trace the progress calculation.", Assumption: &planned, Team: []Assignment{{"repair", "builder", "Repair progress"}}}, 0)
	edit := project.Edit{Path: info.Path, Before: "  if (completed <= required) return \"continue\";\n", After: "  if (completed < required) return \"continue\";\n"}
	patch := Action{Kind: "patch", Edits: []project.Edit{edit}, Text: "Move the boundary"}
	complete(t, s, take(), Action{Kind: "note", Text: "File " + info.Path + "\n" + in.Files[info.Path]}, 0)
	complete(t, s, take(), patch, 0)
	read := take()
	if read.Task.Role != "builder" || read.Task.Failures != 1 {
		t.Fatal("note substituted for a file read")
	}
	complete(t, s, read, Action{Kind: "read", Path: info.Path}, 0)
	builder := take()
	if len(builder.Task.Reads) != 1 || builder.Task.Reads[0].Digest != Digest([]byte(in.Files[info.Path])) {
		t.Fatal("missing read receipt")
	}
	complete(t, s, builder, patch, 0)
	verifier := take()
	if verifier.Task.Role != "verifier" || verifier.Checks == nil || verifier.Checks.Cases[0].Expect.Value != marker || len(verifier.Posts)+len(verifier.Messages) > 0 {
		t.Fatal("invalid verifier inputs")
	}
	answer := Outcome{Action: Action{Kind: "verdict", Text: "Synthetic test result"}, Verified: true, Scores: &CheckScores{Baseline: info.Count - 1, Candidate: info.Count, Total: info.Count}}
	different := verifier
	different.Checks = nil
	if err = s.Complete(t.Context(), different, answer); !errors.Is(err, ErrStale) {
		t.Fatal("missing suite accepted", err)
	}
	if err = s.Complete(t.Context(), verifier, answer); err != nil {
		t.Fatal(err)
	}
	complete(t, s, take(), Action{Kind: "deliver", Text: "Untrusted claim"}, 0)
	detail := inspect(t, s, p, id)
	clean(detail)
	if detail.Mission.State != "delivered" || detail.Mission.Candidate != verifier.Task.Artifact || len(detail.Effects) != 0 || !strings.Contains(detail.Mission.Result, "Synthetic test result") || strings.Contains(detail.Mission.Result, "Untrusted") {
		t.Fatal("incorrect local delivery", detail.Mission)
	}
	if err = s.View(t.Context(), p, func(tx *Tx) error {
		export, err := tx.SelectedPatch(id)
		if err != nil {
			return err
		}
		clean(export)
		proof := detail.PlanOutcome
		note := detail.WorkingAssumption
		if note == nil || note.Assumption == nil || *note.Assumption != planned || proof == nil || proof.TestedFunction != info.Function || proof.Mission != id || proof.Patch != export.Candidate || proof.Verdict != export.Verdict || proof.Assumption != note.ID || proof.Revision != detail.Mission.Revision || !slices.Equal(proof.Paths, []string{info.Path}) || proof.Scores == nil || *proof.Scores != *answer.Scores {
			t.Fatal("missing or inconsistent comparison", proof)
		}
		text, refs := tx.answer(detail.Mission, "Did the delivery follow the plan?")
		if !strings.Contains(text, planned.Premise) || !strings.Contains(text, "Changed "+info.Path) || !strings.Contains(text, "Tested "+info.Function) || !strings.Contains(text, "Passing checks went") || !slices.Contains(refs, export.Candidate) || !slices.Contains(refs, export.Verdict) {
			t.Fatal("plan answer", text, refs)
		}
		for _, change := range []func(*Mission){
			func(m *Mission) { m.Revision++ },
			func(m *Mission) { m.AssumptionID = "missing" },
			func(m *Mission) { m.Withheld = m.Revision },
			func(m *Mission) { m.Candidate = export.Verdict },
			func(m *Mission) { m.State = "running" },
			func(m *Mission) { m.Repairing = true },
		} {
			other := detail.Mission
			change(&other)
			if tx.planOutcome(other, note) != nil {
				t.Fatal("exposed outcome after change", other.ID)
			}
		}
		values, err := in.Prepare()
		if err != nil || export.ReviewHash == "" || export.ReviewHash != project.ReviewHash(in.Snapshot, info, values) {
			t.Fatal("patch is detached from the reviewed submission", err)
		}
		for _, table := range []string{"missions", "tasks", "exposures", "messages", "artifacts", "expenses", "posts", "events"} {
			var leaked bool
			if !tx.read("SELECT EXISTS(SELECT 1 FROM ensemble."+table+" WHERE strpos(data::text,$1)>0)", &leaked, marker) || leaked {
				t.Fatal("unexpected marker", table, tx.failure)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return s, p, q, in, id
}

func TestMissingExpectedOutput(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	var in project.Submission
	if err := json.Unmarshal([]byte(`{"checks":{"cases":[{"args":[true]}]}}`), &in); err != nil {
		t.Fatal(err)
	}
	err := s.Write(t.Context(), p, func(tx *Tx) error {
		_, err := tx.Command("missing", "import", in, func() (Receipt, error) { t.Fatal("invalid payload reached mutation"); return Receipt{}, nil })
		return err
	})
	if !errors.Is(err, ErrInvalid) {
		t.Fatal("expected input rejection", err)
	}
}
