package core

import (
	"errors"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/fixture"
	"github.com/eoisa/isa-harness/internal/project"
)

func offerPatch(t *testing.T, s *Store, p Principal, edits []project.Edit, passes bool) string {
	t.Helper()
	root := take(t, s, p, 0)
	complete(t, s, root, Action{Kind: "fork", Team: []Assignment{{"Builder", "builder", "Repair invitations"}}}, 0)
	builder := take(t, s, p, 0)
	complete(t, s, builder, Action{Kind: "patch", Edits: edits, Text: "Candidate"}, 0)
	verifier := take(t, s, p, 0)
	if verifier.Task.Role != "verifier" || len(verifier.Artifacts) != 1 {
		t.Fatal("no independent verifier")
	}
	if err := s.Complete(t.Context(), verifier, Outcome{Action: Action{Kind: "verdict", Text: "Trusted check"}, Verified: passes}); err != nil {
		t.Fatal(err)
	}
	return verifier.Artifacts[0].ID
}

func TestSelectExactCandidate(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := makeMission(t, s, p, 100, false)
	bad := offerPatch(t, s, p, []project.Edit{{Path: fixture.File, Before: "The destination", After: "The workspace"}}, false)
	good := offerPatch(t, s, p, fixture.Patch(), true)
	for _, chosen := range []string{"", bad, good} {
		root := take(t, s, p, 10)
		complete(t, s, root, Action{Kind: "deliver", Text: "Validated handoff", Artifact: chosen}, 3)
		d := inspect(t, s, p, id)
		if chosen != good {
			if len(d.Effects) != 0 || d.Mission.State != "running" {
				t.Fatal("ambiguous or failed patch released", chosen, d.Mission)
			}
			continue
		}
		if d.Mission.Candidate != good || d.Mission.Spent != 9 || d.Mission.Held != 0 || len(d.Effects) != 4 {
			t.Fatal("metering or delivery", d.Mission)
		}
		for _, e := range d.Effects {
			if e.Artifact != good {
				t.Fatal("mismatched target", e)
			}
		}
	}
}

func TestInterruptedPublication(t *testing.T) {
	s := database(t)
	for _, when := range []string{"first write", "lost receipt", "repeat pause", "final write"} {
		t.Run(when, func(t *testing.T) {
			p := seed(t, s)
			id := makeMission(t, s, p, 100, false)
			good := offerPatch(t, s, p, fixture.Patch(), true)
			root := take(t, s, p, 100)
			complete(t, s, root, Action{Kind: "deliver", Text: "Verified outcome", Artifact: good}, 100)
			next := func() Dispatch {
				t.Helper()
				d, err := s.NextEffect(t.Context(), p.Scope)
				if err != nil {
					t.Fatal(err)
				}
				if err := s.AuthorizeRelease(t.Context(), d); err != nil {
					t.Fatal(err)
				}
				return d
			}
			if g := outcomesFor(t, s, p).Groups[0]; g.Active != 1 || g.Initial+g.Reentered != 0 || g.PerDelivery != nil {
				t.Fatal("premature delivery credit", g)
			}
			pause := func() { runCommand(t, s, p, id, Control{Action: "pause"}) }
			success := func(d Dispatch) {
				t.Helper()
				r := Result{Reference: "local://" + d.Effect.Target, Head: d.Candidate.Hash}
				if err := s.Confirm(t.Context(), d, r); err != nil {
					t.Fatal(err)
				}
				if err := s.Confirm(t.Context(), d, r); !errors.Is(err, ErrStale) {
					t.Fatal("replayed receipt", err)
				}
			}
			if when == "final write" {
				for range 3 {
					success(next())
				}
			}
			d := next()
			for _, edit := range []func(*Dispatch){
				func(x *Dispatch) { x.Effect.Target = "4-issue-other" },
				func(x *Dispatch) { x.Mission.Goal = "different" },
				func(x *Dispatch) { x.Candidate.ID = "other" },
				func(x *Dispatch) { x.Snapshot.Base = "other" },
				func(x *Dispatch) { x.Steps = nil },
				func(x *Dispatch) { x.Reconcile = !x.Reconcile },
			} {
				tampered := d
				edit(&tampered)
				if err := s.AuthorizeRelease(t.Context(), tampered); !errors.Is(err, ErrStale) {
					t.Fatal("altered operation authorized", err)
				}
				if err := s.Confirm(t.Context(), tampered, Result{Unknown: true}); !errors.Is(err, ErrStale) {
					t.Fatal("altered operation confirmed", err)
				}
			}
			pause()
			if err := s.AuthorizeRelease(t.Context(), d); !errors.Is(err, ErrStale) {
				t.Fatal("write allowed after pause", err)
			}
			if when == "first write" || when == "final write" {
				success(d)
			} else {
				check := func() Dispatch {
					t.Helper()
					mustWrite(t, s, p, func(tx *Tx) error { _, err := tx.RetryReadback(d.Effect.ID); return err })
					read := next()
					if !read.Reconcile || read.Effect.ID != d.Effect.ID {
						t.Fatal("readback became write")
					}
					changed := read
					changed.Reconcile = false
					if err := s.AuthorizeRelease(t.Context(), changed); !errors.Is(err, ErrStale) {
						t.Fatal("readback flag removed", err)
					}
					return read
				}
				read := check()
				if err := s.Confirm(t.Context(), d, Result{Unknown: true}); !errors.Is(err, ErrStale) {
					t.Fatal("old response accepted", err)
				}
				if when == "repeat pause" {
					pause()
					if err := s.AuthorizeRelease(t.Context(), read); !errors.Is(err, ErrStale) {
						t.Fatal("check allowed after pause")
					}
					read = check()
				}
				if err := s.Confirm(t.Context(), read, Result{Pending: true}); err != nil {
					t.Fatal(err)
				}
				interim := inspect(t, s, p, id)
				if interim.Mission.State != "paused" || interim.Effects[0].State != "unknown" {
					t.Fatal("lost read-back fence")
				}
				success(check())
			}
			if _, err := s.NextEffect(t.Context(), p.Scope); !errors.Is(err, ErrIdle) {
				t.Fatal("mission resumed on its own", err)
			}
			if m := inspect(t, s, p, id).Mission; m.State != "paused" || m.CheckOnly != "" {
				t.Fatal(m)
			}
			runCommand(t, s, p, id, Control{Action: "resume"})
			if when != "final write" {
				for range 3 {
					success(next())
				}
			}
			m := inspect(t, s, p, id).Mission
			if m.State != "delivered" || !strings.HasPrefix(m.Result, "Verified outcome") || m.Held != 0 || m.Spent != 100 {
				t.Fatal(m)
			}
			if _, err := s.NextEffect(t.Context(), p.Scope); !errors.Is(err, ErrIdle) {
				t.Fatal("replayed after delivery", err)
			}
			if g := outcomesFor(t, s, p).Groups[0]; g.Route != "practice" || g.Reentered != 1 || g.Initial != 0 || g.Activity.Resumed != 1 || g.Items[0].Delivered == nil || g.Spent != 100 || g.PerDelivery == nil || *g.PerDelivery != 100 {
				t.Fatal("resumed publication", g)
			}
		})
	}
}

func TestPatchExportChecksAuthorityAndExactCandidate(t *testing.T) {
	s := database(t)
	p, q := seed(t, s), seed(t, s)
	id := makeMission(t, s, p, 100, false)
	_ = offerPatch(t, s, p, []project.Edit{{Path: fixture.File, Before: "The destination", After: "Another destination"}}, false)
	selected := offerPatch(t, s, p, fixture.Patch(), true)
	root := take(t, s, p, 0)
	complete(t, s, root, Action{Kind: "deliver", Text: "Verified outcome", Artifact: selected}, 0)
	lookup := func(who Principal) (PatchExport, error) {
		var got PatchExport
		err := s.View(t.Context(), who, func(tx *Tx) error {
			v, err := tx.SelectedPatch(id)
			stamped, check := tx.ReviewPatch(id)
			if !errors.Is(err, check) || check == nil && (stamped.PatchExport != v || stamped.VerdictUnix <= 0 || stamped.Pin() != v.Pin()) {
				t.Fatal("verdict export changed authorization or receipt", err, check)
			}
			got = v
			return err
		})
		return got, err
	}
	if _, err := lookup(p); !errors.Is(err, ErrMissing) {
		t.Fatal("not delivered", err)
	}
	for range 4 {
		d, err := s.NextEffect(t.Context(), p.Scope)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Confirm(t.Context(), d, Result{Head: d.Candidate.Hash, Reference: "local://" + d.Effect.Target}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := lookup(p)
	next, diff, applied := fixture.Source().Apply(fixture.Patch())
	if err != nil || applied != nil || got.Diff != diff || got.Candidate != selected || got.CandidateHash != next.Hash() || got.BaseHash != fixture.Source().Hash() || got.Digest != Digest([]byte(diff)) || got.Verdict == "" {
		t.Fatal("different candidate", got, err)
	}
	if _, err = lookup(q); !errors.Is(err, ErrMissing) {
		t.Fatal("cross-tenant patch", err)
	}
	mustWrite(t, s, p, func(tx *Tx) error { m, err := tx.Mission(id); m.Withheld = m.Revision; tx.putMission(&m); return err })
	if _, err = lookup(p); !errors.Is(err, ErrMissing) {
		t.Fatal("withheld patch", err)
	}
}
