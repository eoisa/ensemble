package core

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/project"
)

var teamEdits = []project.Edit{{Path: "src/second.js", Before: "closed", After: "open"}, {Path: "src/first.js", Before: "off", After: "on"}}

// A team uses the ordinary retrieval, delegation and verifier paths. Return
// its next planning job with both the changes and their verdicts in scope.
func planningTurn(t *testing.T, s *Store, p Principal, nested, passes bool, edits []project.Edit) (Job, Action) {
	t.Helper()
	snap := project.Snapshot{Name: "Gates", Brief: "Preserve both gates.", Files: map[string]string{"src/first.js": "const first = 'off';\n", "src/second.js": "const second = 'closed';\n"}}
	mustWrite(t, s, p, func(tx *Tx) error {
		source, err := tx.Import(snap)
		if err != nil {
			return err
		}
		_, err = tx.Create(NewMission{Mode: Connected, Snapshot: source.ID, Goal: "Improve both steps", Budget: Micro, Binding: "w", Roles: []string{"lead", "builder", "coordinator"}, Editable: []string{"src/first.js", "src/second.js"}, Deliverable: "change"})
		return err
	})
	if nested {
		complete(t, s, take(t, s, p, 1), Action{Kind: "fork", Team: []Assignment{{"Both", "coordinator", "Group and assess changes"}}}, 1)
	}
	complete(t, s, take(t, s, p, 1), Action{Kind: "fork", Team: []Assignment{{"A", "builder", "First gate"}, {"B", "builder", "Second gate"}}}, 1)
	a := Action{Kind: "integrate", Text: "Both checks must agree on eligibility.", Parts: make([]string, 2)}
	for range 6 {
		j := take(t, s, p, 1)
		switch j.Task.Role {
		case "builder":
			i := strings.Index("AB", j.Task.Name)
			if len(j.Task.Reads) == 0 {
				complete(t, s, j, Action{Kind: "read", Path: edits[i].Path}, 1)
			} else {
				complete(t, s, j, Action{Kind: "patch", Edits: []project.Edit{edits[i]}, Text: "Change " + j.Task.Name}, 1)
			}
		case "verifier":
			if len(j.Artifacts) != 1 || len(j.Posts)+len(j.Messages) > 0 {
				t.Fatal("not isolated")
			}
			part := j.Artifacts[0]
			a.Parts[strings.Index("AB", part.Title)] = part.ID
			if err := s.Complete(t.Context(), j, Outcome{Action: Action{Kind: "verdict", Text: "Individual result"}, Verified: passes, Charge: 1}); err != nil {
				t.Fatal(err)
			}
		default:
			t.Fatalf("unexpected %s", j.Task.Role)
		}
	}
	if a.Parts[0] == "" || a.Parts[1] == "" {
		t.Fatal("missing component checks")
	}
	j := take(t, s, p, 1)
	if nested != (j.Task.Role == "coordinator") || len(j.Artifacts) != 4 {
		t.Fatal("planning inputs", j.Task.Role, len(j.Artifacts))
	}
	return j, a
}

func TestIntegrateRequiresNewVerdict(t *testing.T) {
	s := database(t)
	for _, nested := range []bool{false, true} {
		p := seed(t, s)
		j, a := planningTurn(t, s, p, nested, false, teamEdits)
		complete(t, s, j, a, 1)
		v := take(t, s, p, 1)
		if v.Task.Role != "verifier" || v.Task.Parent != j.Task.ID || !v.Task.Grant.Verify || v.Task.Grant.Edit || len(v.Artifacts) != 1 || len(v.Messages)+len(v.Posts) > 0 {
			t.Fatal("combined verification", v.Task)
		}
		combined := v.Artifacts[0]
		if combined.Author != j.Task.Attempt || combined.Hash == "" || len(combined.Parts) != 2 || len(combined.Edits) != 2 || combined.Edits[0].Path != teamEdits[1].Path {
			t.Fatal(combined)
		}
		mustWrite(t, s, p, func(tx *Tx) error {
			for i, link := range combined.Parts {
				_, proof, err := tx.assessed(j.Mission, a.Parts[i])
				if err != nil || proof.Passed || link.Patch != a.Parts[i] || link.Verdict != proof.ID {
					t.Fatal(link, err)
				}
				if _, _, err := tx.candidate(j.Mission, link.Patch); err == nil {
					t.Fatal("failed part was releasable")
				}
			}
			if _, _, err := tx.candidate(j.Mission, combined.ID); err == nil {
				t.Fatal("inherited proof")
			}
			return nil
		})
		if _, err := s.Claim(t.Context(), p.Scope, quote(0)); !errors.Is(err, ErrIdle) {
			t.Fatal("planner woke before check", err)
		}
		if err := s.Complete(t.Context(), v, Outcome{Action: Action{Kind: "verdict", Text: "Both gates passed"}, Verified: true, Charge: 1}); err != nil {
			t.Fatal(err)
		}
		next := take(t, s, p, 1)
		if next.Task.ID != j.Task.ID || !strings.Contains(strings.Join(next.Task.History, " "), combined.ID) {
			t.Fatal("wrong parent")
		}
		// Reversing the part list must not allocate another verifier.
		slices.Reverse(a.Parts)
		complete(t, s, next, a, 1)
		next = take(t, s, p, 1)
		if next.Task.ID != j.Task.ID || next.Task.Failures != 1 {
			t.Fatal("duplicate verification", next.Task.Role)
		}
		if nested {
			complete(t, s, next, Action{Kind: "report", Text: "Combined candidate checked."}, 1)
			next = take(t, s, p, 1)
		}
		complete(t, s, next, Action{Kind: "deliver", Text: "Done", Artifact: combined.ID}, 1)
		d := inspect(t, s, p, j.Mission.ID)
		if d.Mission.State != "delivered" || d.Mission.Candidate != combined.ID || len(d.Effects) > 0 || len(d.Artifacts) != 6+map[bool]int{true: 1}[nested] || !strings.Contains(d.Mission.Result, "src/first.js, src/second.js") {
			t.Fatal(d.Mission, len(d.Artifacts))
		}
		if err := s.View(t.Context(), p, func(tx *Tx) error {
			export, err := tx.SelectedPatch(d.Mission.ID)
			if err == nil && (export.Candidate != combined.ID || export.CandidateHash != combined.Hash || export.Diff != combined.Body || strings.Count(export.Diff, "--- a/") != 2) {
				t.Fatal("different export")
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestIntegratePassingPartsCanStillFail(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	j, a := planningTurn(t, s, p, false, true, teamEdits)
	complete(t, s, j, a, 1)
	v := take(t, s, p, 1)
	if err := s.Complete(t.Context(), v, Outcome{Action: Action{Kind: "verdict", Text: "Combined change breaks a safety case"}, Charge: 1}); err != nil {
		t.Fatal(err)
	}
	complete(t, s, take(t, s, p, 1), Action{Kind: "deliver", Text: "The old checks passed", Artifact: v.Task.Artifact}, 1)
	d := inspect(t, s, p, j.Mission.ID)
	if d.Mission.State != "running" || len(d.Effects) > 0 || d.Mission.Candidate != "" {
		t.Fatal("released failed integration")
	}
	complete(t, s, take(t, s, p, 1), Action{Kind: "deliver", Text: "One passed", Artifact: a.Parts[0]}, 1)
	if inspect(t, s, p, j.Mission.ID).Mission.Candidate != a.Parts[0] {
		t.Fatal("lost original proof")
	}
}

func TestIntegrateScope(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	j, a := planningTurn(t, s, p, false, false, teamEdits)
	mustWrite(t, s, p, func(tx *Tx) error {
		forbidden := []func(*Mission, *Task, *Action){
			func(m *Mission, _ *Task, _ *Action) { m.Mode = Local },
			func(m *Mission, _ *Task, _ *Action) { m.Deliverable = "report" },
			func(m *Mission, _ *Task, _ *Action) { m.Revision++ },
			func(m *Mission, _ *Task, _ *Action) { m.Withheld = m.Revision },
			func(m *Mission, _ *Task, _ *Action) { m.Editable = []string{teamEdits[0].Path} },
			func(_ *Mission, x *Task, _ *Action) { x.Attempt = ID("attempt") },
			func(_ *Mission, x *Task, _ *Action) { x.Depth = MaxDepth },
			func(_ *Mission, x *Task, _ *Action) { x.Role = "builder" },
			func(_ *Mission, x *Task, _ *Action) { x.Grant.Delegate = nil },
			func(_ *Mission, x *Task, _ *Action) { x.Grant.Plan = false },
			func(_ *Mission, _ *Task, a *Action) { a.Edits = teamEdits },
			func(_ *Mission, _ *Task, a *Action) { a.Artifact = "invented" },
			func(_ *Mission, _ *Task, a *Action) { a.Parts = []string{a.Parts[0], ID("artifact")} },
			func(_ *Mission, _ *Task, a *Action) { a.Parts = []string{a.Parts[1], a.Parts[1]} },
			func(_ *Mission, _ *Task, a *Action) { a.Parts = a.Parts[:1] },
			func(_ *Mission, _ *Task, a *Action) { a.Parts = make([]string, 13) },
		}
		for i, change := range forbidden {
			m, x, b := j.Mission, j.Task, a
			change(&m, &x, &b)
			if err := tx.integrate(m, &x, b); !errors.Is(err, ErrDenied) && !errors.Is(err, ErrInvalid) {
				t.Fatal("scope", i, err)
			}
		}
		return nil
	})
	complete(t, s, j, Action{Kind: "note", Parts: a.Parts, Text: "wrong form"}, 1)
	d := inspect(t, s, p, j.Mission.ID)
	if len(d.Tasks) != 5 || len(d.Artifacts) != 4 || len(d.Effects) > 0 || d.Mission.Held != 0 || d.Mission.Spent != 8 {
		t.Fatal(d.Mission, len(d.Tasks), len(d.Artifacts))
	}
	other := seed(t, s)
	overlap := slices.Clone(teamEdits)
	overlap[1] = overlap[0]
	overlap[1].After = "different"
	k, b := planningTurn(t, s, other, false, false, overlap)
	complete(t, s, k, b, 1)
	latest := take(t, s, other, 1)
	if latest.Task.ID != k.Task.ID || latest.Task.Failures != 1 || !strings.Contains(strings.Join(latest.Task.History, " "), "overlap") {
		t.Fatal("overlap", latest.Task)
	}
}

func TestIntegrateOlderEvidence(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	j, a := planningTurn(t, s, p, false, false, teamEdits)
	original := slices.Clone(j.Artifacts)
	for i := range 17 {
		complete(t, s, j, Action{Kind: "fork", Team: []Assignment{{"Alternate", "builder", "Try one different policy"}}}, 1)
		edit := teamEdits[0]
		edit.After = strings.Repeat("x", i+1)
		complete(t, s, take(t, s, p, 1), Action{Kind: "read", Path: edit.Path}, 1)
		complete(t, s, take(t, s, p, 1), Action{Kind: "patch", Edits: []project.Edit{edit}, Text: "Alternative"}, 1)
		check := take(t, s, p, 1)
		if check.Task.Role != "verifier" {
			t.Fatal("missing verifier")
		}
		complete(t, s, check, Action{Kind: "verdict", Text: "Did not resolve sign-in"}, 1)
		j = take(t, s, p, 1)
	}
	if len(j.Artifacts) != 32 {
		t.Fatal("fixture needs a full recent window")
	}
	for _, item := range j.Artifacts {
		if slices.ContainsFunc(original, func(x Artifact) bool { return x.ID == item.ID }) {
			t.Fatal("original still visible")
		}
	}
	complete(t, s, j, Action{Kind: "catalog"}, 1)
	j = take(t, s, p, 1)
	if len(j.Task.Reads) != 1 || !slices.Contains(j.Task.Reads[0].Listed, a.Parts[0]) {
		t.Fatal("older items not discoverable")
	}
	// Listing IDs is not enough. The input must include the actual evidence.
	complete(t, s, j, a, 1)
	j = take(t, s, p, 1)
	if j.Task.Failures != 1 || !strings.Contains(j.Task.History[0], "evidence") {
		t.Fatal("combined by ID alone", j.Task.History)
	}
	for _, kind := range []string{"patch", "verdict"} {
		for _, item := range original {
			if item.Kind == kind {
				complete(t, s, j, Action{Kind: "evidence", Artifact: item.ID}, 1)
				j = take(t, s, p, 1)
			}
		}
		if kind == "patch" {
			complete(t, s, j, a, 1)
			j = take(t, s, p, 1)
			if j.Task.Failures != 2 || !strings.Contains(j.Task.History[1], "verdict") {
				t.Fatal("omitted earlier verdict")
			}
		}
	}
	if err := s.View(t.Context(), p, func(tx *Tx) error {
		input, err := tx.Inputs(j.Task.Attempt)
		for _, item := range original {
			if !slices.Contains(input.Artifacts, item.ID) {
				t.Fatal("lost retrieved record", item.ID)
			}
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	complete(t, s, j, a, 1)
	check := take(t, s, p, 1)
	if check.Task.Role != "verifier" || len(check.Artifacts) != 1 || len(check.Artifacts[0].Parts) != 2 || len(check.Artifacts[0].Paths) != 2 {
		t.Fatal("retrieved components not accepted")
	}
}
