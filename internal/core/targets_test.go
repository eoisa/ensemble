package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/eoisa/isa-harness/internal/project"
)

func TestHelperGrants(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	data, err := os.ReadFile("../../examples/return.json")
	if err != nil {
		t.Fatal(err)
	}
	var input project.Submission
	if err = json.Unmarshal(data, &input); err != nil {
		t.Fatal(err)
	}
	const marker = "withheld-joint-expected-result"
	input.Checks.Cases[0].Expect.Value = marker
	var id string
	mustWrite(t, s, p, func(tx *Tx) error {
		src, err := tx.ImportSubmission(input)
		if err != nil {
			return err
		}
		r, err := tx.Create(NewMission{Snapshot: src.ID, Goal: "Improve invitation return", LocalModel: DeviceModel, Deliverable: "change", Binding: "checker"})
		id = r.ID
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
		if err != nil {
			t.Fatal(err)
		}
		if !j.Mission.splitChecks() || !slices.Equal(j.Mission.Helpers, input.Checks.Helpers) {
			t.Fatal("mission lost its declared helpers")
		}
		if j.Task.Role == "verifier" {
			if j.Checks == nil || j.Task.Grant.Target != "" || len(j.Artifacts) != 1 || len(j.Messages)+len(j.Posts) != 0 {
				t.Fatal("wrong checker inputs")
			}
		} else {
			b, err := json.Marshal(j)
			if err != nil || j.Checks != nil || bytes.Contains(b, []byte(marker)) {
				t.Fatal("answers leaked to model")
			}
		}
		return j
	}
	entry := input.Checks.Path
	helper := input.Checks.Helpers[0].Path
	start := next()
	a := Action{Kind: "fork", Team: []Assignment{{"A", "builder", "Entry"}, {"B", "builder", "Deadline"}}}
	for _, targets := range []map[string]string{nil, {"A": helper}, {"A": helper, "B": helper}, {"A": helper, "B": "src/unknown.js"}, {"A": helper, "B": entry, "unknown": entry}} {
		tasks := []Task{{Name: "A", Role: "builder", Grant: grant("builder", false)}, {Name: "B", Role: "builder", Grant: grant("builder", false)}}
		if err := restrictEdits(start.Mission, tasks, targets); err == nil {
			t.Fatal("invalid targets", targets)
		}
	}
	a.Targets = map[string]string{"A": entry, "B": helper}
	complete(t, s, start, a, 0)
	var parts []string
	for range 6 {
		j := next()
		x := j.Task
		switch x.Role {
		case "builder":
			file, other := entry, helper
			edit := project.Edit{Path: entry, Before: "  if (!member && !consent) return \"denied\";\n", After: "  if (!member || !consent) return \"denied\";\n"}
			if x.Name == "B" {
				file, other = helper, entry
				edit = project.Edit{Path: helper, Before: "  return ageMinutes <= 30;\n", After: "  return ageMinutes < 30;\n"}
			}
			if x.Grant.Target != file {
				t.Fatal("wrong file", x.Grant)
			}
			if err := s.View(t.Context(), p, func(tx *Tx) error {
				e, err := tx.Inputs(x.Attempt)
				if err != nil || e.Target != file {
					t.Fatal("receipt lost grant", err)
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			forged := j
			forged.Task.Grant.Target = other
			if err := s.Renew(t.Context(), forged); !errors.Is(err, ErrStale) {
				t.Fatal("replaced target", err)
			}
			if len(x.Reads) == 0 {
				mustWrite(t, s, p, func(tx *Tx) error {
					trial := x
					if err := tx.apply(&j.Mission, &trial, Outcome{Action: Action{Kind: "read", Path: other}}); !errors.Is(err, ErrDenied) {
						t.Fatal("broadened read", err)
					}
					return nil
				})
				complete(t, s, j, Action{Kind: "read", Path: file}, 0)
			} else {
				complete(t, s, j, Action{Kind: "patch", Text: "Proposal", Edits: []project.Edit{edit}}, 0)
			}
		case "verifier":
			parts = append(parts, x.Artifact)
			if err := s.Complete(t.Context(), j, Outcome{Action: Action{Kind: "verdict", Text: "Incomplete"}, Scores: &CheckScores{Baseline: 23, Candidate: 24, Total: 48}}); err != nil {
				t.Fatal(err)
			}
		default:
			t.Fatal("unexpected turn", x.Role)
		}
	}
	lead := next()
	if len(parts) != 2 || lead.Task.Role != "lead" {
		t.Fatal("missing earlier checks")
	}
	complete(t, s, lead, Action{Kind: "integrate", Text: "Both policies affect sign-in.", Parts: parts}, 0)
	v := next()
	if len(v.Artifacts[0].Parts) != 2 || v.Task.Role != "verifier" {
		t.Fatal("wrong combined check")
	}
	if err := s.Complete(t.Context(), v, Outcome{Action: Action{Kind: "verdict", Text: "All checked"}, Verified: true, Scores: &CheckScores{Baseline: 23, Candidate: 48, Total: 48}}); err != nil {
		t.Fatal(err)
	}
	complete(t, s, next(), Action{Kind: "deliver", Text: "Verified", Artifact: v.Task.Artifact}, 0)
	d := inspect(t, s, p, id)
	b, _ := json.Marshal(d)
	if d.Mission.State != "delivered" || len(d.Effects) > 0 || len(d.Artifacts) != 6 || bytes.Contains(b, []byte(marker)) {
		t.Fatal("unsafe or incomplete delivery")
	}
}

func TestProtectedScoreConsistency(t *testing.T) {
	for _, c := range []CheckScores{{-1, 2, 2}, {3, 2, 2}, {2, -1, 2}, {2, 3, 2}, {0, 0, 0}, {1, 1, 100001}} {
		if c.Valid(true) || c.Valid(false) {
			t.Fatal("invalid counts", c)
		}
	}
	for n := 1; n <= 12; n++ {
		for i := 0; i <= n; i++ {
			for j := 0; j <= n; j++ {
				c := CheckScores{i, j, n}
				pass := i < n && j == n
				if !c.Valid(pass) || c.Valid(!pass) {
					t.Fatal("mismatched count", c)
				}
			}
		}
	}
}
