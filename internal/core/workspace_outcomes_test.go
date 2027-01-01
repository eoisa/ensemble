package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func workspaceResults(t *testing.T, s *Store, p Principal, window, until string) WorkspaceChangeReport {
	t.Helper()
	var report WorkspaceChangeReport
	if err := s.View(t.Context(), p, func(tx *Tx) error {
		var err error
		report, err = tx.WorkspaceOutcomes(window, until)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return report
}
func TestWorkspaceOutcomes(t *testing.T) {
	s := database(t)
	p, q := seed(t, s), seed(t, s)
	var before time.Time
	mustWrite(t, s, p, func(tx *Tx) error {
		before = tx.Now.Add(-time.Hour)
		put := func(id, owner, state string, spend int64, modify func(*Mission)) {
			m := Mission{ID: "private_" + id, Owner: owner, Goal: "Improve onboarding private goal", Mode: Connected, Deliverable: "change", Created: before, Revision: 1, Generation: 1, State: state, Candidate: "private_proof", Budget: 500, Spent: spend, Publish: true}
			if modify != nil {
				modify(&m)
			}
			tx.putMission(&m)
			if state == "delivered" {
				tx.Event(m.ID, "mission.delivered", "private summary")
			}
		}
		put("first", "sam", "delivered", 10, nil)
		put("second", "alex", "delivered", 30, func(m *Mission) { m.Created = before.Add(30 * time.Minute); m.Revision = 2 })
		put("hidden", "alex", "delivered", 20, func(m *Mission) { m.Withheld = m.Revision })
		put("stopped", "sam", "failed", 40, nil)
		put("open", "alex", "blocked", 15, func(m *Mission) { m.Held = 5; m.Publish = false })
		put("practice", "sam", "delivered", 0, func(m *Mission) { m.Mode = Local; m.Deliverable = "" })
		put("report", "sam", "delivered", 20, func(m *Mission) { m.Deliverable = "report" })
		put("old", "alex", "delivered", 400, func(m *Mission) { m.Created = tx.Now.Add(-31 * 24 * time.Hour) })
		return tx.failure
	})
	report := workspaceResults(t, s, p, "", "")
	if !report.Complete || report.Scanned != 7 || report.Excluded != 1 || len(report.Groups) != 3 || report.Window != "7d" || report.Until.Sub(report.From) != 7*24*time.Hour {
		t.Fatal(report)
	}
	data, _ := json.Marshal(report)
	for _, forbidden := range []string{"private", "proof", "alex", "sam", "goal", "items", "mission", "owner"} {
		if strings.Contains(string(data), forbidden) {
			t.Fatalf("unexpected %q in %s", forbidden, data)
		}
	}
	for _, g := range report.Groups {
		switch g.Route {
		case "publish":
			if g.Started != 4 || g.Initial != 1 || g.WithoutFollowUp != 1 || g.Reentered != 1 || g.Withheld != 1 || g.Closed != 1 || g.Spent != 100 || g.PerDelivery == nil || *g.PerDelivery != 50 || g.PerDeliveryWithoutFollowUp == nil || *g.PerDeliveryWithoutFollowUp != 100 || g.MedianDeliveryMS == nil || *g.MedianDeliveryMS != 2_700_000 {
				t.Fatal(g)
			}
		case "connected":
			if g.Waiting != 1 || g.Spent != 15 || g.Held != 5 || g.PerDelivery != nil || g.PerDeliveryWithoutFollowUp != nil || g.MedianDeliveryMS != nil {
				t.Fatal(g)
			}
		case "practice":
			if g.Initial != 1 || g.Started != 1 || g.PerDelivery == nil || *g.PerDelivery != 0 {
				t.Fatal(g)
			}
		default:
			t.Fatal(g)
		}
	}
	if out := workspaceResults(t, s, q, "30d", ""); out.Scanned != 0 || !out.Complete || len(out.Groups) > 0 {
		t.Fatal(out)
	}
	if out := outcomesFor(t, s, p); out.Scanned != 4 {
		t.Fatalf("owner report changed %#v", out)
	}
	for _, id := range []string{"sam", "zoe", "bot"} {
		err := s.View(t.Context(), Principal{p.Scope, id}, func(tx *Tx) error { _, err := tx.WorkspaceOutcomes("1h", ""); return err })
		if !errors.Is(err, ErrDenied) {
			t.Fatal(id, err)
		}
	}
	// Windows select starts, never the timestamp of a more recent delivery.
	until := before.UTC().Format(time.RFC3339Nano)
	if a := workspaceResults(t, s, p, "1h", until); a.Scanned != 0 {
		t.Fatal(a)
	}
	until = before.Add(time.Hour).UTC().Format(time.RFC3339Nano)
	if a := workspaceResults(t, s, p, "1h", until); a.Scanned != 7 || a.Until.Format(time.RFC3339Nano) != until {
		t.Fatal(a)
	}
	for _, args := range [][2]string{{"90d", ""}, {"1h", "now"}, {"1h", "2199-02-01T10:00:00Z"}, {"24h", "2020-01-01T00:00:00.0000001Z"}, {"1h", "2020-01-01T00:00:00+01:00"}} {
		err := s.View(t.Context(), p, func(tx *Tx) error { _, err := tx.WorkspaceOutcomes(args[0], args[1]); return err })
		if !errors.Is(err, ErrInvalid) {
			t.Fatal(args, err)
		}
	}
}

func TestWorkspaceOutcomesLimit(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	put := func(from, n int) {
		mustWrite(t, s, p, func(tx *Tx) error {
			for i := range n {
				m := Mission{ID: fmt.Sprintf("trial_%03d", i+from), Owner: p.User, Created: tx.Now, Mode: Connected, Deliverable: "change", Revision: 1, Generation: 1, State: "failed", Budget: 50, Spent: 2}
				tx.putMission(&m)
			}
			return tx.failure
		})
	}
	put(0, WorkspaceOutcomeLimit)
	if r := workspaceResults(t, s, p, "24h", ""); !r.Complete || r.Scanned != WorkspaceOutcomeLimit || len(r.Groups) != 1 || r.Groups[0].Started != WorkspaceOutcomeLimit || r.Groups[0].Spent != 2*WorkspaceOutcomeLimit || r.Groups[0].PerDelivery != nil {
		t.Fatal(r)
	}
	put(WorkspaceOutcomeLimit, 2)
	if r := workspaceResults(t, s, p, "24h", ""); r.Complete || r.Scanned != WorkspaceOutcomeLimit+1 || len(r.Groups) != 0 || r.Excluded != 0 {
		t.Fatal(r)
	}
}

func TestWorkspaceOutcomesReservation(t *testing.T) {
	g := &ChangeGroup{Route: "connected", Initial: 1, WithoutFollowUp: 1, Waiting: 1, Spent: 45, Held: 1, Items: []ChangeOutcome{{}, {}}}
	if got := workspaceTotals(g); got.PerDelivery != nil || got.PerDeliveryWithoutFollowUp != nil {
		t.Fatal("pending rate", got)
	}
}
