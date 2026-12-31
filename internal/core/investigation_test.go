package core

import (
	"errors"
	"reflect"
	"slices"
	"testing"
)

func TestInvestigateIndependently(t *testing.T) {
	s := database(t)
	p, other := seed(t, s), seed(t, s)
	id := deviceMission(t, s, p, "report")
	prev := inspect(t, s, p, id).Mission
	ref := MissionRef{ID: id, Revision: prev.Revision, Generation: prev.Generation}
	in := NewMission{InvestigationOf: &ref, Goal: "Trace the sign-in return independently.", Snapshot: prev.Snapshot, Budget: prev.BaseBudget, Deliverable: "report", Mode: Local, Binding: prev.Binding, LocalModel: DeviceModel}
	start := func(actor Principal, q NewMission) (string, error) {
		var next string
		err := s.Write(t.Context(), actor, func(tx *Tx) error {
			r, err := tx.Create(q)
			next = r.ID
			return err
		})
		return next, err
	}
	if _, err := start(p, in); !errors.Is(err, ErrConflict) {
		t.Fatal("undelivered", err)
	}
	j, err := s.Claim(t.Context(), p.Scope, devicePrice)
	if err != nil {
		t.Fatal(err)
	}
	complete(t, s, j, Action{Kind: "deliver", Text: "An untrusted answer from the first team."}, 0)
	before := inspect(t, s, p, id)
	prev = before.Mission
	if prev.State != "delivered" {
		t.Fatal(prev)
	}
	if _, err := start(other, in); !errors.Is(err, ErrMissing) {
		t.Fatal("wrong workspace", err)
	}
	if _, err := start(Principal{p.Scope, "sam"}, in); !errors.Is(err, ErrDenied) {
		t.Fatal("wrong owner", err)
	}
	for i, mutate := range []func(*NewMission){
		func(q *NewMission) { q.InvestigationOf.Revision++ },
		func(q *NewMission) { q.InvestigationOf.Generation++ },
		func(q *NewMission) { q.Budget++ },
		func(q *NewMission) { q.Budget = 0 },
		func(q *NewMission) { q.Publish = true },
		func(q *NewMission) { q.Deliverable = "change" },
		func(q *NewMission) { q.Forum = true },
		func(q *NewMission) { q.ToolIDs = []string{"extra"} },
		func(q *NewMission) { q.Snapshot = "" },
		func(q *NewMission) { q.Snapshot = "different" },
		func(q *NewMission) { q.Binding = "changed" },
		func(q *NewMission) { q.Mode = Connected; q.LocalModel = "" },
		func(q *NewMission) { q.ReviewSlots = 100 },
		func(q *NewMission) { q.RepairLimit = 1 },
		func(q *NewMission) { q.LocalModel = "" },
	} {
		copy, copyRef := in, ref
		copy.InvestigationOf = &copyRef
		mutate(&copy)
		if _, err := start(p, copy); err == nil {
			t.Fatalf("override %d", i)
		}
	}
	child, err := start(p, in)
	if err != nil {
		t.Fatal(err)
	}
	after := inspect(t, s, p, id)
	if !reflect.DeepEqual(after.Mission, prev) || len(after.Messages) != len(before.Messages)+1 {
		t.Fatal("altered delivery", after.Mission)
	}
	link := after.Messages[len(after.Messages)-1]
	if link.Mission != id || link.Investigation != child || link.Kind != "investigation" || link.Author != p.User {
		t.Fatal(link)
	}
	next := inspect(t, s, p, child)
	m := next.Mission
	if m.InvestigationOf == nil || *m.InvestigationOf != ref || m.ID == id || m.State != "running" || m.Goal != in.Goal || m.Snapshot != prev.Snapshot ||
		m.Revision != 1 || m.Generation != 1 || m.DeviceTurns != 0 || m.Held != 0 || m.Spent != 0 || len(m.Context) != 0 || m.Publish || m.Forum || m.Topic != "" || len(m.Tools) != 0 ||
		len(next.Artifacts) != 0 || len(next.Messages) != 1 || next.Messages[0].Text != in.Goal || len(next.Expenses) != 0 || len(next.Effects) != 0 {
		t.Fatal(m)
	}
	lead, err := s.Claim(t.Context(), p.Scope, devicePrice)
	if err != nil {
		t.Fatal(err)
	}
	if lead.Mission.ID != child || lead.Task.Goal != in.Goal || lead.Task.Grant.Edit || lead.Task.Grant.Forum || len(lead.Artifacts) != 0 || slices.Contains(lead.Task.Grant.Delegate, "builder") {
		t.Fatal(lead.Task)
	}
	complete(t, s, lead, Action{Kind: "deliver", Text: "Fresh report."}, 0)
	if inspect(t, s, p, child).Mission.State != "delivered" {
		t.Fatal("report failed")
	}
}

func TestInvestigateConnectedScope(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	var prev Mission
	mustWrite(t, s, p, func(tx *Tx) error {
		r, err := tx.Create(NewMission{Mode: Connected, Binding: "live-binding", Goal: "Review the invitation policy.", Budget: 100, Providers: []string{"openai", "anthropic"}, Roles: []string{"lead", "builder", "analyst"}})
		if err != nil {
			return err
		}
		prev, err = tx.Mission(r.ID)
		if err != nil {
			return err
		}
		prev.State = "delivered"
		prev.Budget = 500
		tx.putMission(&prev)
		return tx.failure
	})
	in := NewMission{InvestigationOf: &MissionRef{ID: prev.ID, Revision: prev.Revision, Generation: prev.Generation}, Mode: Connected, Binding: prev.Binding, Snapshot: prev.Snapshot, Goal: "Compare the groups.", Deliverable: "report", Budget: 75, Providers: []string{"openai"}, Roles: []string{"lead", "analyst"}}
	mustWrite(t, s, p, func(tx *Tx) error {
		for i, mutate := range []func(*NewMission){
			func(q *NewMission) { q.Providers = []string{"unlisted"} },
			func(q *NewMission) { q.Roles = []string{"lead", "builder"} },
			func(q *NewMission) { q.Roles = []string{"lead", "researcher"} },
			func(q *NewMission) { q.Providers = nil },
			func(q *NewMission) { q.Roles = nil },
			func(q *NewMission) { q.Budget = prev.Budget },
			func(q *NewMission) { q.Binding = "replacement" },
			func(q *NewMission) { q.SourceReview = "different" },
		} {
			bad := in
			mutate(&bad)
			if err := tx.checkInvestigation(bad); !errors.Is(err, ErrDenied) {
				t.Fatalf("override %d, %v", i, err)
			}
		}
		r, err := tx.Create(in)
		if err != nil {
			return err
		}
		m, err := tx.Mission(r.ID)
		if err != nil {
			return err
		}
		if m.Budget != 75 || m.BaseBudget != 75 || m.Slots > 16 || m.SourceReview != prev.SourceReview || m.Binding != prev.Binding || m.Publish || m.Forum {
			t.Fatal(m)
		}
		prev.Withheld = prev.Revision
		tx.putMission(&prev)
		if err := tx.checkInvestigation(in); !errors.Is(err, ErrDenied) {
			t.Fatal("withdrawn", err)
		}
		return nil
	})
}
