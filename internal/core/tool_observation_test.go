package core

import (
	"testing"
	"time"

	"github.com/eoisa/isa-harness/internal/fixture"
)

// Deterministic receipt exercise. The separate WASI test checks real host
// callbacks. No interval from this synthetic adapter is performance evidence.
func TestToolProgressRequiresIndependentVerdict(t *testing.T) {
	s := database(t)
	for _, tc := range []string{"complete", "missing candidate", "overlap", "mixed receipt", "superseded"} {
		t.Run(tc, func(t *testing.T) {
			p := seed(t, s)
			var id string
			mustWrite(t, s, p, func(tx *Tx) error {
				r, err := tx.Create(NewMission{Mode: Local, Binding: "test", LocalModel: DeviceModel, Goal: "Improve onboarding", Deliverable: "change"})
				id = r.ID
				return err
			})
			claim := func() Job {
				j, err := s.Claim(t.Context(), p.Scope, func(_ Scope, _ Mission, x Task) (Quote, error) {
					if x.Role == "verifier" {
						return Quote{Provider: "local/wasi-invite-checker"}, nil
					}
					return DeviceQuote(), nil
				})
				if err != nil {
					t.Fatal(err)
				}
				return j
			}
			j := claim()
			complete(t, s, j, Action{Kind: "fork", Team: []Assignment{{"Repair", "builder", "Repair invitations."}}}, 0)
			j = claim()
			complete(t, s, j, Action{Kind: "read", Path: fixture.File}, 0)
			j = claim()
			complete(t, s, j, Action{Kind: "patch", Edits: fixture.Patch(), Text: "Candidate"}, 0)
			j = claim()
			at, err := s.CheckIn(t.Context(), []Job{j})
			if err != nil || j.Task.Role != "verifier" {
				t.Fatal(err, j.Task.Role)
			}
			r := Outcome{Clock: at, Action: Action{Kind: "verdict", Text: "Test suite completed."}}
			start := time.Now()
			r.Tests[0].Output(start)
			time.Sleep(35 * time.Millisecond)
			r.Tests[0].Output(time.Now())
			if tc != "missing candidate" {
				next := time.Now()
				if tc == "overlap" {
					next = start
				}
				r.Tests[1].Output(next)
				time.Sleep(35 * time.Millisecond)
				r.Tests[1].Output(time.Now())
			}
			if tc == "mixed receipt" {
				r.Stream.Output(start)
				r.Stream.Output(time.Now())
			}
			if tc == "superseded" {
				runCommand(t, s, p, id, Control{Action: "pause"})
			}
			err = s.Complete(t.Context(), j, r)
			if (err == nil) == (tc == "superseded") {
				t.Fatal(tc, err)
			}
			if err = s.View(t.Context(), p, func(tx *Tx) error {
				m, err := tx.Mission(id)
				if err != nil {
					return err
				}
				a, err := tx.Activity(m)
				if err != nil {
					return err
				}
				result := a.Summary
				if tc == "complete" {
					if result.Peak != 1 || result.ToolMean <= 0 || result.ModelMean != 0 || result.Accepted != 2 || a.TestAttempts != 1 || a.Recorded != 1 || a.Status != "observed_streams_and_tests" {
						t.Fatal(a)
					}
				} else if a.Recorded != 0 || result.Accepted != 0 || result.ToolMean != 0 || result.Peak != 0 {
					t.Fatal(a)
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
}
