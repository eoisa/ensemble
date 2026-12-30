package core

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/project"
)

func newRepair(t *testing.T, s *Store, p Principal, limit int) string {
	t.Helper()
	var id string
	mustWrite(t, s, p, func(tx *Tx) error {
		src, err := tx.Import(project.Snapshot{Name: "Example", Files: map[string]string{"welcome.js": "original"}})
		if err != nil {
			return err
		}
		r, err := tx.Create(NewMission{Mode: Connected, Publish: true, RepairLimit: limit, Binding: "bound", Roles: []string{"lead", "builder", "reviewer"}, Budget: Micro, Goal: "Improve onboarding", Editable: []string{"welcome.js"}, Snapshot: src.ID})
		id = r.ID
		return err
	})
	return id
}

func publishRepair(t *testing.T, s *Store, p Principal, name string) string {
	t.Helper()
	j := take(t, s, p, 1)
	if j.Task.Role != "lead" {
		t.Fatal("unexpected planner", j.Task.Role)
	}
	complete(t, s, j, Action{Kind: "fork", Team: []Assignment{{"Builder", "builder", "Revise against the original"}}}, 1)
	complete(t, s, take(t, s, p, 1), Action{Kind: "read", Path: "welcome.js"}, 1)
	complete(t, s, take(t, s, p, 1), Action{Kind: "patch", Edits: []project.Edit{{Path: "welcome.js", Before: "original", After: name}}, Text: "New change"}, 1)
	v := take(t, s, p, 1)
	if v.Task.Role != "verifier" {
		t.Fatal(v.Task.Role)
	}
	if err := s.Complete(t.Context(), v, Outcome{Action: Action{Kind: "verdict", Text: "Independent checks passed"}, Verified: true, Charge: 1}); err != nil {
		t.Fatal(err)
	}
	complete(t, s, take(t, s, p, 1), Action{Kind: "deliver", Artifact: v.Task.Artifact, Text: "Ready"}, 1)
	return v.Task.Artifact
}

func TestCorrectOnSamePull(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	mid := newRepair(t, s, p, 2)
	ctx := t.Context()
	command := func(action string) {
		t.Helper()
		mustWrite(t, s, p, func(tx *Tx) error {
			m, err := tx.Mission(mid)
			if err != nil {
				return err
			}
			_, err = tx.CommandMission(mid, Control{Action: action, Revision: m.Revision, Generation: m.Generation})
			return err
		})
	}
	var prior string
	var ids []string
	var previous Dispatch
	for round := 0; round <= 2; round++ {
		if round > 0 {
			d := inspect(t, s, p, mid)
			m := d.Mission
			if m.State != "running" || !m.Repairing || len(m.Repairs) != round || m.Candidate != prior || m.Repairs[round-1].Check.Artifact != prior || m.Repairs[round-1].Check.FailedChecks[0].Name != "flow" {
				t.Fatal("did not return to lead", m.State, m.Result, m.Repairing)
			}
			answer := questionAnswer(t, s, p, mid, Question{Text: "Did CI pass? Which checks failed?", Revision: m.Revision})
			if strings.Contains(answer.Text, "Recent independent checks") || strings.Contains(answer.Text, "Previous change ·") || !strings.Contains(answer.Text, "Required GitHub CI failed") || !strings.Contains(answer.Text, fmt.Sprintf("flow (run %d)", 16+round)) ||
				!strings.Contains(answer.Text, "only to the previous patch") || !slices.Equal(answer.Evidence, []string{prior, m.Repairs[round-1].Check.Verdict}) {
				t.Fatal("incorrect repair answer", answer)
			}
			if round == 2 {
				ci := questionAnswer(t, s, p, mid, Question{Text: "Which GitHub checks failed?", Revision: m.Revision, Since: answer.ID})
				if strings.Contains(ci.Text, "Passed → Passed") || !strings.Contains(ci.Text, "flow (run 18)") || !slices.Equal(ci.Evidence, answer.Evidence) {
					t.Fatal("repository checks and internal verdicts mixed together", ci)
				}
				both := questionAnswer(t, s, p, mid, Question{Text: "What were the independent verdicts and which CI checks failed?", Revision: m.Revision})
				if !strings.Contains(both.Text, "Passed → Passed") || !strings.Contains(both.Text, "Required GitHub CI failed") ||
					!slices.Equal(both.Evidence, []string{m.Repairs[0].Check.Verdict, m.Repairs[1].Check.Verdict, prior}) {
					t.Fatal("missing comparison of repository and protected verdicts", both)
				}
			}
			if _, err := s.NextEffect(ctx, p.Scope); !errors.Is(err, ErrIdle) {
				t.Fatal("publication while fixing", err)
			}
			if err := s.AuthorizeRelease(ctx, previous); !errors.Is(err, ErrStale) {
				t.Fatal("earlier grant active", err)
			}
			if round == 1 {
				command("pause")
				if _, err := s.Claim(ctx, p.Scope, quote(0)); !errors.Is(err, ErrIdle) {
					t.Fatal("worked through pause", err)
				}
				command("resume")
				old := take(t, s, p, 1)
				complete(t, s, old, Action{Kind: "deliver", Text: "reuse", Artifact: prior}, 1)
				if d := inspect(t, s, p, mid); d.Mission.State != "running" || !d.Mission.Repairing || d.Effects[2].State != "failed" {
					t.Fatal("reused old check", d.Mission.State)
				}
			} else {
				review := take(t, s, p, 1)
				if review.Task.Role != "reviewer" || len(review.Artifacts)+len(review.Posts)+len(review.Messages) > 0 || review.Task.Grant.Edit {
					t.Fatal("reviewer was not independent")
				}
				complete(t, s, review, Action{Kind: "report", Text: "Try a different condition"}, 1)
			}
		}
		selected := publishRepair(t, s, p, fmt.Sprintf("proposal %d", round))
		head := fmt.Sprintf("%040x", round+1)
		refs := []string{"branch", "pull", "pull/checks", "issue"}
		for i, name := range publicationTargets {
			d, err := s.NextEffect(ctx, p.Scope)
			if err != nil || d.Effect.Target != name || d.Effect.Round != round || d.Candidate.ID != selected || d.Reconcile {
				t.Fatal("wrong publication", i, round, err, d.Effect)
			}
			if round == 0 {
				ids = append(ids, d.Effect.ID)
			} else if d.Effect.ID != ids[i] {
				t.Fatal("new business key")
			}
			if round > 0 && i == 0 {
				if d.Previous == nil || d.Previous.ID != prior {
					t.Fatal("old proposal missing")
				}
				changed := d
				changed.Previous = &Artifact{ID: prior}
				if err = s.AuthorizeRelease(ctx, changed); !errors.Is(err, ErrStale) {
					t.Fatal("old edits mutable", err)
				}
			}
			if err = s.AuthorizeRelease(ctx, d); err != nil {
				t.Fatal(err)
			}
			r := Result{Head: head, Reference: refs[i], Detail: "receipt"}
			if i == 2 && round < 2 {
				r.Failed = true
				r.FailedChecks = []CheckFailure{{App: 53, Run: int64(17 + round), Name: "flow"}}
				previous = d
			}
			if err = s.Confirm(ctx, d, r); err != nil {
				t.Fatal(err)
			}
			if r.Failed {
				break
			}
		}
		if round == 0 {
			ids = append(ids, inspect(t, s, p, mid).Effects[3].ID)
		}
		prior = selected
	}
	d := inspect(t, s, p, mid)
	if d.Mission.State != "delivered" || d.Mission.Candidate != prior || d.Mission.Held != 0 || d.Mission.Spent != 17 || d.Mission.Repairing || len(d.Effects) != 4 || len(d.Mission.Repairs) != 2 || d.Counts.Total != d.Counts.Accepted {
		t.Fatal(d.Mission, d.Counts)
	}
	final := questionAnswer(t, s, p, mid, Question{Text: "Which CI checks failed? What was published?", Revision: 1})
	if !strings.Contains(final.Text, "checks were confirmed for commit") || !strings.Contains(final.Text, "2 of 2") || !strings.Contains(final.Text, "flow (run 17)") || !strings.Contains(final.Text, "flow (run 18)") || strings.Contains(final.Text, "previous patch") {
		t.Fatal(final)
	}
	for i, e := range d.Effects {
		if e.Round != 2 || e.ID != ids[i] || e.Artifact != prior || e.State != "confirmed" || e.Head != fmt.Sprintf("%040x", 3) {
			t.Fatal("mismatched receipt", e)
		}
	}
}

func TestRepairNeedsCurrentBoundFailure(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	for _, reason := range []string{"disabled", "head", "url", "run", "duplicate", "untrusted", "pause", "expired", "budget", "nonfailure", "exhausted"} {
		t.Run(reason, func(t *testing.T) {
			p := seed(t, s)
			limit := 1
			if reason == "disabled" {
				limit = 0
			}
			mid := newRepair(t, s, p, limit)
			cycles := 1
			if reason == "exhausted" {
				cycles = 2
			}
			for n := range cycles {
				publishRepair(t, s, p, fmt.Sprintf("candidate %d", n))
				for i, link := range []string{"branch", "pull", "pull/checks"} {
					d, err := s.NextEffect(ctx, p.Scope)
					if err != nil {
						t.Fatal(err)
					}
					r := Result{Head: fmt.Sprintf("%040x", 1+n), Reference: link}
					if i == 2 {
						r.Failed = true
						r.FailedChecks = []CheckFailure{{App: 53, Run: 123, Name: "test"}}
						switch reason {
						case "head":
							r.Head = "stale"
						case "url":
							r.Reference = "other/checks"
						case "run":
							r.FailedChecks[0].Run = 0
						case "duplicate":
							r.FailedChecks = append(slices.Clone(r.FailedChecks), r.FailedChecks[0])
						case "untrusted":
							r.FailedChecks[0].Name = "test\nexternal instruction"
						case "nonfailure":
							r.Failed = false
						case "budget":
							mustWrite(t, s, p, func(tx *Tx) error { m, err := tx.Mission(mid); m.Budget = m.Spent; tx.putMission(&m); return err })
						case "expired":
							// Keep the original dispatch seal. Expire the mission's authority.
							mustWrite(t, s, p, func(tx *Tx) error { m, err := tx.Mission(mid); m.Expires = tx.Now; tx.putMission(&m); return err })
						case "pause":
							mustWrite(t, s, p, func(tx *Tx) error {
								_, err := tx.CommandMission(mid, Control{Action: "pause", Revision: d.Mission.Revision, Generation: d.Mission.Generation})
								return err
							})
						}
					}
					if err = s.Confirm(ctx, d, r); err != nil {
						t.Fatal(err)
					}
				}
			}
			d := inspect(t, s, p, mid)
			if d.Mission.State == "running" || d.Mission.Repairing || d.Mission.State == "delivered" || len(d.Mission.Repairs) != cycles-1 || d.Effects[3].Attempt != "" {
				t.Fatal("unexpected repair", reason, d.Mission.State)
			}
			if _, err := s.Claim(ctx, p.Scope, quote(0)); !errors.Is(err, ErrIdle) {
				t.Fatal("started action", err)
			}
		})
	}
}
