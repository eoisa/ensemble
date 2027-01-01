package core

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/eoisa/isa-harness/internal/project"
)

func holdoutCandidate(t *testing.T, s *Store, p Principal, id string, replacement string) string {
	t.Helper()
	j := take(t, s, p, 1)
	if j.Task.Role != "lead" {
		t.Fatal("expected lead", j.Task.Role)
	}
	complete(t, s, j, Action{Kind: "fork", Team: []Assignment{{"Builder", "builder", "Revise against the original"}}}, 1)
	complete(t, s, take(t, s, p, 1), Action{Kind: "read", Path: "welcome.js"}, 1)
	complete(t, s, take(t, s, p, 1), Action{Kind: "patch", Edits: []project.Edit{{Path: "welcome.js", Before: "  return x > 0;\n", After: replacement}}, Text: "New change"}, 1)
	v := take(t, s, p, 1)
	if v.Task.Role != "verifier" {
		t.Fatal(v.Task.Role)
	}
	if err := s.Complete(t.Context(), v, Outcome{Action: Action{Kind: "verdict", Text: "Independent checks passed"}, Verified: true, Charge: 1}); err != nil {
		t.Fatal(err)
	}
	complete(t, s, take(t, s, p, 1), Action{Kind: "deliver", Artifact: v.Task.Artifact, Text: "Ready"}, 1)
	if inspect(t, s, p, id).Mission.Candidate != v.Task.Artifact {
		t.Fatal("candidate changed")
	}
	return v.Task.Artifact
}
func startHoldout(t *testing.T, s *Store, p Principal) string {
	t.Helper()
	var id string
	mustWrite(t, s, p, func(tx *Tx) error {
		source := project.Snapshot{Name: "Example", Files: map[string]string{"welcome.js": "function start(x) {\n  return x > 0;\n}\n"}}
		src, err := tx.Import(source)
		if err != nil {
			return err
		}
		in := NewMission{Mode: Connected, Publish: true, RequireHoldout: true, SourceReview: project.ReviewHash(source, project.CheckInfo{}, nil), RepairLimit: 1, Binding: "bound", Roles: []string{"lead", "builder", "reviewer"}, Budget: Micro, Goal: "Improve onboarding", Editable: []string{"welcome.js"}, Snapshot: src.ID}
		preview, err := tx.PreviewLaunch(in)
		if err != nil {
			return err
		}
		if !preview.RequireHoldout {
			t.Fatal("owner checks hidden")
		}
		in.RequireEachFile = true
		strict, err := tx.PreviewLaunch(in)
		if err != nil || !strict.RequireHoldout || !strict.RequireEachFile || strict.ID == preview.ID {
			t.Fatal("missing policy distinction", err)
		}
		in.PreviewID = strict.ID
		weaker := in
		weaker.RequireEachFile = false
		if _, err := tx.Create(weaker); err == nil {
			t.Fatal("dropping the file check reused consent")
		}
		impossible := in
		impossible.RequireHoldout = false
		impossible.PreviewID = ""
		if _, err := tx.PreviewLaunch(impossible); err == nil {
			t.Fatal("file checks without owner checks")
		}
		missing := in
		missing.RequireEachFile = false
		missing.RequireHoldout = false
		if _, err := tx.Create(missing); err == nil {
			t.Fatal("dropping the check reused launch consent")
		}
		r, err := tx.Create(in)
		id = r.ID
		return err
	})
	holdoutCandidate(t, s, p, id, "  return x >= 0;\n")
	return id
}

func TestOwnerReleaseFence(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	mid := startHoldout(t, s, p)
	ctx := t.Context()
	control := func(action string) error {
		return s.Write(ctx, p, func(tx *Tx) error {
			m, err := tx.Mission(mid)
			if err != nil {
				return err
			}
			_, err = tx.CommandMission(mid, Control{Action: action, Revision: m.Revision, Generation: m.Generation})
			return err
		})
	}
	issue := func() Dispatch {
		t.Helper()
		d, err := s.NextEffect(ctx, p.Scope)
		if err != nil || !d.CheckingHoldout() || d.ReleasePassed() || d.Reconcile || s.AuthorizeRelease(ctx, d) == nil {
			t.Fatal("review became release", d.Effect, err)
		}
		return d
	}
	first := issue()
	if !first.Mission.RequireEachFile {
		t.Fatal("file policy not conveyed to publisher")
	}
	weaker := first
	weaker.Mission.RequireEachFile = false
	if err := s.Confirm(ctx, first, weaker.HoldoutDecision(true)); !errors.Is(err, ErrDenied) {
		t.Fatal("accepted weaker evidence", err)
	}
	forgery := first.HoldoutDecision(true)
	forgery.Holdout.Checked = "other"
	if err := s.Confirm(ctx, first, forgery); !errors.Is(err, ErrDenied) {
		t.Fatal("bad receipt", err)
	}
	if err := control("pause"); err != nil {
		t.Fatal(err)
	}
	if err := s.Confirm(ctx, first, first.HoldoutDecision(true)); !errors.Is(err, ErrStale) {
		t.Fatal("review crossed pause", err)
	}
	if err := control("resume"); err != nil {
		t.Fatal(err)
	}
	retry := issue()
	if retry.Effect.Attempt == first.Effect.Attempt {
		t.Fatal("stale dispatch")
	}
	if err := s.Confirm(ctx, retry, Result{Failed: true}); err != nil {
		t.Fatal(err)
	}
	if inspect(t, s, p, mid).Mission.State != "partial" {
		t.Fatal("controller proceeded without checks")
	}
	if err := control("resume"); err != nil {
		t.Fatal(err)
	}
	good := issue()
	if err := s.Confirm(ctx, good, good.HoldoutDecision(true)); err != nil {
		t.Fatal(err)
	}
	var proof *HoldoutReceipt
	for i, ref := range []string{"branch", "pull", "pull/checks"} {
		d, err := s.NextEffect(ctx, p.Scope)
		if err != nil || !d.ReleasePassed() || d.CheckingHoldout() || d.Reconcile || s.AuthorizeRelease(ctx, d) != nil {
			t.Fatal("release denied", i, err, d.Effect)
		}
		weaker := d
		weaker.Mission.RequireEachFile = false
		if weaker.ReleasePassed() {
			t.Fatal("changed policy reused prior proof")
		}
		proof = d.Steps[0].Holdout
		if proof == nil || !proof.Passed || proof.Attempt != good.Effect.Attempt || proof.At.IsZero() {
			t.Fatal("missing acceptance")
		}
		response := Result{Reference: ref, Head: "0000000000000000000000000000000000000001", Detail: "receipt"}
		if i == 2 {
			response.Failed = true
			response.FailedChecks = []CheckFailure{{App: 53, Run: 17, Name: "flow"}}
		}
		if err := s.Confirm(ctx, d, response); err != nil {
			t.Fatal(err)
		}
	}
	holdoutCandidate(t, s, p, mid, "  return x !== 0;\n")
	again := issue()
	if again.Effect.Round != 1 || again.Effect.Holdout != nil || again.Mission.Repairs[0].Branch.Holdout == nil {
		t.Fatal("owner decision crossed repair")
	}
	if err := s.Confirm(ctx, again, good.HoldoutDecision(true)); !errors.Is(err, ErrDenied) {
		t.Fatal("old result accepted", err)
	}
	if err := s.Confirm(ctx, again, again.HoldoutDecision(false)); err != nil {
		t.Fatal(err)
	}
	d := inspect(t, s, p, mid)
	if d.Mission.State != "partial" || d.Effects[0].Holdout == nil || d.Effects[0].Holdout.Passed || d.Effects[0].Holdout.Checked == proof.Checked {
		t.Fatal("missing refusal")
	}
	err := s.View(ctx, p, func(tx *Tx) error {
		text, _ := tx.publicationAnswer(d.Mission)
		if !strings.Contains(text, "Extra owner checks rejected this patch") {
			t.Fatal("wrong publication answer", text)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := control("resume"); !errors.Is(err, ErrInvalid) {
		t.Fatal("a rejected change was resumed", err)
	}
	if _, err := s.NextEffect(ctx, p.Scope); !errors.Is(err, ErrIdle) {
		t.Fatal("rejected publication advanced", err)
	}
}

func TestOwnerReleaseLostReview(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	mid := startHoldout(t, s, p)
	ctx := t.Context()
	d, err := s.NextEffect(ctx, p.Scope)
	if err != nil || !d.CheckingHoldout() {
		t.Fatal("review not issued", err)
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		var e Effect
		if !tx.get("effects", d.Effect.ID, &e) {
			return ErrInvalid
		}
		e.Until = tx.Now.Add(-time.Second)
		tx.save("effects", e.ID, e, mid)
		return nil
	})
	if err := s.Confirm(ctx, d, d.HoldoutDecision(true)); !errors.Is(err, ErrStale) {
		t.Fatal("late success", err)
	}
	replacement, err := s.NextEffect(ctx, p.Scope)
	if err != nil || !replacement.CheckingHoldout() || replacement.Effect.Attempt == d.Effect.Attempt || replacement.Reconcile {
		t.Fatal("wrong recovery", err)
	}
	if err := s.Confirm(ctx, replacement, replacement.HoldoutDecision(true)); err != nil {
		t.Fatal(err)
	}
	branch, err := s.NextEffect(ctx, p.Scope)
	if err != nil || branch.Reconcile || s.AuthorizeRelease(ctx, branch) != nil {
		t.Fatal("no fresh branch", err)
	}
}
