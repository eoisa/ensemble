package core

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestPreviewLaunch(t *testing.T) {
	d := deployment()
	private := "private-billing-reference"
	q := Quote{Account: private, Provider: "test/model", MaxCost: 50, Tokens: 20, RequestsPerMinute: 3, TokensPerMinute: 200, Concurrent: 1}
	d.Prices = map[string]Quote{"lead": q, "analyst": q, "builder": q}
	s := install(t, database(t), d, false)
	ctx := t.Context()
	p := Principal{d.Scope, "admin"}
	in := NewMission{Mode: Connected, Binding: d.Binding, Goal: "Compare the groups", Deliverable: "report", Budget: 75, Forum: true, Roles: []string{"analyst", "lead"}, Providers: []string{"test"}}
	check := func(request NewMission) LaunchPreview {
		t.Helper()
		var result LaunchPreview
		if err := s.View(ctx, p, func(tx *Tx) error {
			before := tx.Head()
			var err error
			result, err = tx.PreviewLaunch(request)
			if err != nil {
				return err
			}
			if tx.Head() != before {
				t.Fatal("preview added an event")
			}
			return tx.failure
		}); err != nil {
			t.Fatal(err)
		}
		return result
	}
	a := check(in)
	if len(a.ID) != 64 || a.LeadStatus != "no_checkin" || a.LeadReserve != 50 || a.Budget != 75 || a.Files < 1 || a.Snapshot == "" || a.RecentWorkers != 0 ||
		len(a.Routes) != 2 || a.Routes[0].Role != "analyst" || a.Routes[1].Role != "lead" || a.Routes[0].Pool != a.Routes[1].Pool {
		t.Fatal(a)
	}
	wire, err := json.Marshal(a)
	if err != nil || strings.Contains(string(wire), private) || strings.Contains(string(wire), d.Binding) || strings.Contains(string(wire), in.Goal) {
		t.Fatal("private preview content", err)
	}
	if err := s.ReportWorker(ctx, d.Scope, 2, 0); err != nil {
		t.Fatal(err)
	}
	b := check(in)
	if b.ID != a.ID || b.LeadStatus != "fits" || b.RecentWorkers != 1 || b.Available != 16 {
		t.Fatal("dynamic observations changed static settings", b)
	}
	cheap := in
	cheap.Budget = 49
	if x := check(cheap); x.LeadStatus != "mission_budget" || x.ID == a.ID {
		t.Fatal(x)
	}
	wait := in
	wait.WaitForOwner = true
	if x := check(wait); x.LeadStatus != "owner_input" || x.ID == a.ID {
		t.Fatal(x)
	}
	start := func(q NewMission) (string, error) {
		var id string
		err := s.Write(ctx, p, func(tx *Tx) error {
			r, err := tx.Create(q)
			id = r.ID
			return err
		})
		return id, err
	}
	for i, mutate := range []func(*NewMission){
		func(q *NewMission) { q.Budget++ },
		func(q *NewMission) { q.Forum = false },
		func(q *NewMission) { q.Goal = "Try another source." },
		func(q *NewMission) { q.WaitForOwner = true },
		func(q *NewMission) { q.Roles = []string{"lead"} },
		func(q *NewMission) { q.PreviewID = "bogus" },
	} {
		copy := in
		copy.PreviewID = a.ID
		mutate(&copy)
		if _, err := start(copy); !errors.Is(err, ErrInvalid) {
			t.Fatalf("override %d, %v", i, err)
		}
	}
	if err := s.View(ctx, p, func(tx *Tx) error {
		if len(tx.Missions()) != 0 || tx.Workspace.Held+tx.Workspace.Spent != 0 {
			t.Fatal("draft affected the ledger")
		}
		return tx.failure
	}); err != nil {
		t.Fatal(err)
	}
	approved := in
	approved.PreviewID = a.ID
	id, err := start(approved)
	if err != nil {
		t.Fatal(err)
	}
	m := inspect(t, s, p, id)
	if m.Mission.PreviewID != a.ID || m.Mission.Topic == "" || m.Counts.Total != 1 {
		t.Fatal(m.Mission)
	}
	j, err := s.Claim(ctx, p.Scope, func(Scope, Mission, Task) (Quote, error) { return q, nil })
	if err != nil {
		t.Fatal(err)
	}
	if j.Mission.ID != id {
		t.Fatal("wrong mission")
	}
	if x := check(in); x.ID != a.ID || x.LeadStatus != "account_limit" || x.Remaining+50 != a.Remaining {
		t.Fatal(x)
	}
}

func TestPreviewCannotSurvivePauseOrChangeOwner(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	in := NewMission{Goal: "Research a change", Mode: Local, Binding: "profile", LocalModel: DeviceModel}
	var preview LaunchPreview
	mustWrite(t, s, p, func(tx *Tx) error {
		var err error
		preview, err = tx.PreviewLaunch(in)
		if err != nil {
			return err
		}
		if preview.LocalCalls != DeviceCalls || preview.LeadReserve != 0 || len(preview.Routes) != 1 {
			t.Fatal(preview)
		}
		if _, err = tx.Safety(SafetyChange{Action: "freeze", Reason: "End of drill"}); err != nil {
			return err
		}
		if _, err = tx.PreviewLaunch(in); !errors.Is(err, ErrDenied) {
			t.Fatal("froze", err)
		}
		_, err = tx.Safety(SafetyChange{Action: "reopen", Revision: tx.Workspace.Revision, Reason: "Ready again"})
		return err
	})
	in.PreviewID = preview.ID
	if err := s.Write(t.Context(), p, func(tx *Tx) error { _, err := tx.Create(in); return err }); !errors.Is(err, ErrInvalid) {
		t.Fatal("old preview", err)
	}
	in.PreviewID = ""
	if err := s.View(t.Context(), Principal{p.Scope, "sam"}, func(tx *Tx) error { _, err := tx.PreviewLaunch(in); return err }); !errors.Is(err, ErrDenied) {
		t.Fatal("non-admin", err)
	}
}
