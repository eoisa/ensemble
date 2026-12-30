package core

import (
	"encoding/json"
	"errors"
	"github.com/eoisa/isa-harness/internal/project"
	"os"
	"strings"
	"testing"
)

func TestPairIntegration(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	const file = "examples/intake/entry.js"
	raw, err := os.ReadFile("../../examples/intake/entry-plan.json")
	if err != nil {
		t.Fatal(err)
	}
	code, err := os.ReadFile("../../" + file)
	if err != nil {
		t.Fatal(err)
	}
	var input project.Submission
	if err = json.Unmarshal(raw, &input); err != nil {
		t.Fatal(err)
	}
	input.Files = map[string]string{file: string(code)}
	var mid string
	mustWrite(t, s, p, func(tx *Tx) error {
		src, err := tx.ImportSubmission(input)
		if err != nil {
			return err
		}
		r, err := tx.Create(NewMission{Snapshot: src.ID, Goal: "Improve onboarding", LocalModel: DeviceModel, Deliverable: "change", Binding: "checker", Forum: true, TeamOnly: true})
		mid = r.ID
		return err
	})
	next := func() Job {
		t.Helper()
		j, err := s.Claim(t.Context(), p.Scope, func(s Scope, m Mission, x Task) (Quote, error) {
			if x.Role == "verifier" {
				return Quote{Provider: m.DeviceChecker()}, nil
			}
			return devicePrice(s, m, x)
		})
		if err != nil || j.Mission.ID != mid || !j.Mission.PairStatements() || j.Mission.splitChecks() {
			t.Fatal("wrong mission", err)
		}
		if (j.Checks != nil) != (j.Task.Role == "verifier") {
			t.Fatal("wrong recipients of private tests")
		}
		return j
	}
	start := next()
	a := project.Edit{Path: file, Before: "  if (!verified && !accepted) return \"review\";\n", After: "  if (!verified || !accepted) return \"review\";\n"}
	b := project.Edit{Path: file, Before: "  if (taken > limit) return \"wait\";\n", After: "  if (taken >= limit) return \"wait\";\n"}
	both, ok := start.Mission.Checks.Pair(start.Snapshot, a, b)
	if !ok {
		t.Fatal("unrepresentable pair")
	}
	complete(t, s, start, Action{Kind: "fork", Team: []Assignment{{"Access", "builder", "Check prerequisites"}, {"Seats", "builder", "Check seat capacity"}}}, 0)
	var parts []string
	scores := map[string]int{}
	for range 6 {
		j := next()
		switch x := j.Task; x.Role {
		case "builder":
			if len(x.Reads) == 0 {
				complete(t, s, j, Action{Kind: "read", Path: file}, 0)
				continue
			}
			edit := a
			score := 44
			if x.Name == "Seats" {
				edit = b
				score = 24
			}
			mustWrite(t, s, p, func(tx *Tx) error {
				for _, forged := range [][]project.Edit{{a, b}, {both}} {
					m, task := j.Mission, x
					err := tx.apply(&m, &task, Outcome{Action: Action{Kind: "patch", Text: "bypass", Edits: forged}})
					if !errors.Is(err, ErrInvalid) && !errors.Is(err, ErrDenied) {
						t.Fatal("builder broadened authority", err)
					}
				}
				return nil
			})
			complete(t, s, j, Action{Kind: "patch", Text: "One condition", Edits: []project.Edit{edit}}, 0)
			scores[edit.Before] = score
		case "verifier":
			parts = append(parts, x.Artifact)
			if len(j.Artifacts) != 1 || len(j.Artifacts[0].Edits) != 1 {
				t.Fatal("unexpected inputs")
			}
			score := scores[j.Artifacts[0].Edits[0].Before]
			if score == 0 {
				t.Fatal("missing score")
			}
			if err := s.Complete(t.Context(), j, Outcome{Action: Action{Kind: "verdict", Text: "Incomplete"}, Scores: &CheckScores{Baseline: 20, Candidate: score, Total: 48}}); err != nil {
				t.Fatal(err)
			}
		default:
			t.Fatal("unexpected task", x.Role)
		}
	}
	lead := next()
	if len(parts) != 2 || lead.Task.Role != "lead" {
		t.Fatal("missing parts")
	}
	proposal := Action{Kind: "integrate", Text: "Test both independent conditions.", Parts: parts}
	mustWrite(t, s, p, func(tx *Tx) error {
		for i, forge := range []func(*Mission, *Action){
			func(m *Mission, _ *Action) { m.Checks.PairStatements = false },
			func(m *Mission, _ *Action) { m.Publish = true },
			func(m *Mission, _ *Action) { m.Revision++ },
			func(m *Mission, _ *Action) { m.Checks.Count++ },
			func(m *Mission, _ *Action) { m.Editable = []string{"other.js"} },
			func(_ *Mission, a *Action) { a.Parts = []string{parts[0], parts[0]} },
			func(_ *Mission, a *Action) { a.Parts = append([]string{parts[1]}, parts...) },
			func(_ *Mission, a *Action) { a.Edits = []project.Edit{both} },
		} {
			m, x, a := lead.Mission, lead.Task, proposal
			checks := *m.Checks
			m.Checks = &checks
			forge(&m, &a)
			if err := tx.integrate(m, &x, a); !errors.Is(err, ErrDenied) && !errors.Is(err, ErrInvalid) {
				t.Fatalf("invalid pair %d returned %v", i, err)
			}
		}
		return nil
	})
	complete(t, s, lead, proposal, 0)
	v := next()
	if v.Task.Role != "verifier" || len(v.Artifacts) != 1 || len(v.Artifacts[0].Parts) != 2 || len(v.Artifacts[0].Edits) != 1 || v.Artifacts[0].Edits[0] != both || len(v.Posts)+len(v.Messages) != 0 {
		t.Fatal("bad combined verifier")
	}
	if err := s.View(t.Context(), p, func(tx *Tx) error {
		if _, err := tx.SelectedPatch(mid); err == nil {
			t.Fatal("export before grade")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Complete(t.Context(), v, Outcome{Action: Action{Kind: "verdict", Text: "All checked"}, Verified: true, Scores: &CheckScores{Baseline: 20, Candidate: 48, Total: 48}}); err != nil {
		t.Fatal(err)
	}
	complete(t, s, next(), Action{Kind: "deliver", Text: "Verified", Artifact: v.Task.Artifact}, 0)
	d := inspect(t, s, p, mid)
	if d.Mission.State != "delivered" || len(d.Effects) > 0 || len(d.Artifacts) != 6 {
		t.Fatal("unsafe or incomplete delivery")
	}
	if err := s.View(t.Context(), p, func(tx *Tx) error {
		patch, err := tx.SelectedPatch(mid)
		if err != nil {
			return err
		}
		if !strings.Contains(patch.Diff, "+"+a.After) || !strings.Contains(patch.Diff, "+"+b.After) {
			t.Fatal("missing component")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
