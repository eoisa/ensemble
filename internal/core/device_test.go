package core

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/fixture"
	"github.com/eoisa/isa-harness/internal/project"
)

func deviceMission(t *testing.T, s *Store, p Principal, deliverable string) string {
	t.Helper()
	var id string
	mustWrite(t, s, p, func(tx *Tx) error {
		r, err := tx.Create(NewMission{Goal: "Make onboarding better.", Mode: Local, Binding: Digest([]byte("checker")), LocalModel: DeviceModel, Deliverable: deliverable})
		id = r.ID
		return err
	})
	return id
}
func devicePrice(_ Scope, _ Mission, x Task) (Quote, error) {
	if x.Role == "verifier" {
		return Quote{Provider: "local/wasi-invite-checker"}, nil
	}
	return Quote{Provider: "local/" + DeviceModel, Account: "local-device", RequestsPerMinute: 96, TokensPerMinute: 96 * 16384, Tokens: 16384, Concurrent: 2}, nil
}

func TestDeviceAuthority(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	var imported string
	mustWrite(t, s, p, func(tx *Tx) error {
		r, err := tx.Import(fixture.Source())
		imported = r.ID
		return err
	})
	for _, vary := range []func(*Principal, *NewMission){
		func(who *Principal, _ *NewMission) { who.User = "sam" },
		func(who *Principal, _ *NewMission) { who.User = "bot" },
		func(_ *Principal, in *NewMission) { in.Mode = Connected },
		func(_ *Principal, in *NewMission) { in.Publish = true },
		func(_ *Principal, in *NewMission) { in.Snapshot = imported },
		func(_ *Principal, in *NewMission) { in.Binding = "" },
		func(_ *Principal, in *NewMission) { in.LocalModel = "untrusted" },
		func(_ *Principal, in *NewMission) { in.LocalModel = "" },
		func(_ *Principal, in *NewMission) { in.Deliverable = "other" },
	} {
		in := NewMission{Mode: Local, LocalModel: DeviceModel, Binding: "device", Deliverable: "change", Goal: "Improve the product"}
		who := p
		vary(&who, &in)
		if err := s.Write(t.Context(), who, func(tx *Tx) error { _, err := tx.Create(in); return err }); err == nil {
			t.Fatal("unapproved request", who.User, in)
		}
	}
	id := deviceMission(t, s, p, "")
	d := inspect(t, s, p, id)
	m := d.Mission
	if m.Slots != 2 || m.Deliverable != "report" || len(d.Tasks) != 1 || slices.Contains(d.Tasks[0].Grant.Delegate, "builder") {
		t.Fatal("invalid default grants", m)
	}
	for _, action := range []string{"budget", "scale"} {
		err := s.Write(t.Context(), p, func(tx *Tx) error {
			_, err := tx.CommandMission(id, Control{Action: action, Revision: m.Revision, Generation: m.Generation, Proposed: 20 * Micro, OptIn: true})
			return err
		})
		if !errors.Is(err, ErrDenied) {
			t.Fatal(action, err)
		}
	}
	if _, err := s.Claim(t.Context(), p.Scope, quote(1)); !errors.Is(err, ErrIdle) {
		t.Fatal("nonzero external reservation", err)
	}
	d = inspect(t, s, p, id)
	if d.Mission.State != "blocked" || d.Mission.DeviceTurns != 0 || len(d.Expenses) != 0 {
		t.Fatal("unauthorized dispatch")
	}
}

func TestDeviceCallCapAcrossRevisions(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := deviceMission(t, s, p, "report")
	mustWrite(t, s, p, func(tx *Tx) error {
		m, err := tx.Mission(id)
		if err != nil {
			return err
		}
		m.DeviceTurns = DeviceCalls - 2
		tx.putMission(&m)
		_, err = tx.CommandMission(id, Control{Action: "steer", Text: "Measure onboarding", Generation: m.Generation, Revision: m.Revision})
		return err
	})
	lead, err := s.Claim(t.Context(), p.Scope, devicePrice)
	if err != nil || lead.Mission.Revision != 2 || lead.Mission.Slots != 2 {
		t.Fatal("lost authority across revision", err)
	}
	complete(t, s, lead, Action{Kind: "fork", Team: []Assignment{{"check", "analyst", "Check paths"}, {"review", "reviewer", "Review risks"}}}, 0)
	jobs, err := s.ClaimBatch(t.Context(), p.Scope, devicePrice, MaxBatch)
	if err != nil || len(jobs) != 1 {
		t.Fatal("call limit exceeded", len(jobs), err)
	}
	if _, err = s.Claim(t.Context(), p.Scope, devicePrice); !errors.Is(err, ErrIdle) {
		t.Fatal(err)
	}
	complete(t, s, jobs[0], Action{Kind: "block", Text: "Missing operational data"}, 0)
	if _, err = s.Claim(t.Context(), p.Scope, devicePrice); !errors.Is(err, ErrIdle) {
		t.Fatal(err)
	}
	d := inspect(t, s, p, id)
	if d.Mission.State != "blocked" || d.Mission.DeviceTurns != DeviceCalls || d.Mission.Spent != 0 || d.Mission.Held != 0 || len(d.Expenses) != 2 || len(d.Artifacts) != 1 || d.Artifacts[0].Kind != "constraint" {
		t.Fatal("wrong cap or worker interruption", d.Mission)
	}
}

func TestDeviceChangeNeedsTrustedEvidence(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := deviceMission(t, s, p, "change")
	take := func() Job {
		j, err := s.Claim(t.Context(), p.Scope, devicePrice)
		if err != nil {
			t.Fatal(err)
		}
		return j
	}
	complete(t, s, take(), Action{Kind: "deliver", Text: "Claim without evidence"}, 0)
	if d := inspect(t, s, p, id); d.Mission.State != "running" || len(d.Artifacts) > 0 {
		t.Fatal("premature delivery")
	}
	complete(t, s, take(), Action{Kind: "fork", Team: []Assignment{{"repair", "builder", "Restore destination"}}}, 0)
	complete(t, s, take(), Action{Kind: "read", Path: fixture.File}, 0)
	complete(t, s, take(), Action{Kind: "patch", Edits: fixture.Patch(), Text: "Remove wrong destination"}, 0)
	judge := take()
	if judge.Task.Role != "verifier" || judge.Task.Grant.Forum {
		t.Fatal("wrong verifier")
	}
	if err := s.Complete(t.Context(), judge, Outcome{Action: Action{Kind: "verdict", Text: "Independent results · checker 1234"}, Verified: true}); err != nil {
		t.Fatal(err)
	}
	complete(t, s, take(), Action{Kind: "deliver", Text: "Fabricated metrics"}, 0)
	d := inspect(t, s, p, id)
	if d.Mission.DeviceTurns != 5 || d.Mission.State != "publishing" || d.Mission.Candidate != judge.Task.Artifact || !strings.Contains(d.Mission.Result, "Independent results") || strings.Contains(d.Mission.Result, "Fabricated") {
		t.Fatal(d.Mission)
	}
}

func TestLocalRedundantEdits(t *testing.T) {
	src := fixture.Source().Files[fixture.File]
	for input, want := range map[string]bool{
		"":                             false,
		"  return invite.workspace;\n": true,
		"if (returnedFromSignIn) return invite.workspace;": true,
		"if (returnedFromSignIn) return other.workspace;":  false,
	} {
		e := project.Edit{Path: fixture.File, Before: fixture.Patch()[0].Before, After: input}
		if adjacentDuplicate(src, e) != want {
			t.Fatal(input)
		}
	}
}
