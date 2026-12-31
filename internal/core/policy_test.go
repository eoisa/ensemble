package core

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"
)

func mustWrite(t *testing.T, s *Store, p Principal, f func(*Tx) error) {
	t.Helper()
	if err := s.Write(t.Context(), p, f); err != nil {
		t.Fatal(err)
	}
}
func makeMission(t *testing.T, s *Store, p Principal, cents int64, forum bool) string {
	t.Helper()
	var id string
	mustWrite(t, s, p, func(tx *Tx) error {
		r, err := tx.Create(NewMission{Goal: "Test execution", Budget: cents, Forum: forum})
		id = r.ID
		return err
	})
	return id
}
func quote(amount int64) Pricing {
	return func(Scope, Mission, Task) (Quote, error) { return Quote{MaxCost: amount, Provider: "test"}, nil }
}
func take(t *testing.T, s *Store, p Principal, amount int64) Job {
	t.Helper()
	j, err := s.Claim(t.Context(), p.Scope, quote(amount))
	if err != nil {
		t.Fatal(err)
	}
	return j
}
func complete(t *testing.T, s *Store, j Job, a Action, n int64) {
	t.Helper()
	if err := s.Complete(t.Context(), j, Outcome{Action: a, Charge: n}); err != nil {
		t.Fatal(err)
	}
}
func inspect(t *testing.T, s *Store, p Principal, id string) Detail {
	t.Helper()
	var d Detail
	if err := s.View(t.Context(), p, func(tx *Tx) error { var err error; d, err = tx.Detail(id); return err }); err != nil {
		t.Fatal(err)
	}
	return d
}
func TestBudgetRacePauseAndLateCharge(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := makeMission(t, s, p, 100, false)
	root := take(t, s, p, 1)
	complete(t, s, root, Action{Kind: "fork", Team: []Assignment{{"a", "analyst", "first"}, {"b", "analyst", "second"}}}, 0)
	var wg sync.WaitGroup
	acquired := make(chan Job, 10)
	for range 10 {
		wg.Go(func() {
			j, err := s.Claim(t.Context(), p.Scope, quote(95))
			if err == nil {
				acquired <- j
			} else if !errors.Is(err, ErrIdle) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	close(acquired)
	if len(acquired) != 1 {
		t.Fatal("overbooked", len(acquired))
	}
	j := <-acquired
	mustWrite(t, s, p, func(tx *Tx) error { _, err := tx.CommandMission(id, Control{Action: "pause"}); return err })
	if err := s.Renew(t.Context(), j); !errors.Is(err, ErrStale) {
		t.Fatal("lease survived pause", err)
	}
	err := s.Complete(t.Context(), j, Outcome{Action: Action{Kind: "report", Text: "late"}, Charge: 70})
	if !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	d := inspect(t, s, p, id)
	if d.Mission.Spent != 70 || d.Mission.Held != 0 || d.Mission.State != "paused" || len(d.Artifacts) != 0 {
		t.Fatal(d.Mission)
	}
	if err = s.Complete(t.Context(), j, Outcome{Charge: 70}); !errors.Is(err, ErrStale) {
		t.Fatal("repeated bill")
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		if tx.Workspace.Spent != 70 || tx.Workspace.Held != 0 {
			t.Fatal(tx.Workspace)
		}
		_, err := tx.CommandMission(id, Control{Action: "resume", Revision: 1, Generation: 2})
		return err
	})
	if _, err = s.Claim(t.Context(), p.Scope, quote(95)); !errors.Is(err, ErrIdle) {
		t.Fatal("spend exceeded")
	}
	if d = inspect(t, s, p, id); d.Mission.State != "blocked" {
		t.Fatal(d.Mission)
	}
}
func TestAmbiguousCostAndAuthority(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := makeMission(t, s, p, 200, false)
	j := take(t, s, p, 90)
	if err := s.Complete(t.Context(), j, Outcome{Uncertain: true}); err != nil {
		t.Fatal(err)
	}
	d := inspect(t, s, p, id)
	if d.Mission.Held != 90 || d.Mission.State != "paused" {
		t.Fatal(d.Mission)
	}
	err := s.Write(t.Context(), p, func(tx *Tx) error {
		_, e := tx.CommandMission(id, Control{Action: "resume", Revision: 1, Generation: 2})
		return e
	})
	if !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	mustWrite(t, s, p, func(tx *Tx) error { _, e := tx.ReconcileExpense(j.Task.Attempt, "accept maximum"); return e })
	d = inspect(t, s, p, id)
	if d.Mission.Held != 0 || d.Mission.Spent != 90 {
		t.Fatal(d.Mission)
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		_, err := tx.CommandMission(id, Control{Action: "resume", Revision: 1, Generation: 2})
		return err
	})
	next := take(t, s, p, 50)
	complete(t, s, next, Action{Kind: "fork", Team: []Assignment{{"unauthorized", "verifier", "certify me"}}}, 1)
	d = inspect(t, s, p, id)
	if len(d.Tasks) != 1 || d.Mission.State != "blocked" {
		t.Fatal("self verification accepted")
	}
}
func TestStaleApprovalsAndSplitLimits(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := makeMission(t, s, p, 500, false)
	mustWrite(t, s, p, func(tx *Tx) error {
		if _, err := tx.CommandMission(id, Control{Action: "scale", Revision: 1, Generation: 1, Proposed: 5000, Text: "leap"}); !errors.Is(err, ErrLimit) {
			t.Fatal("skipped band", err)
		}
		_, err := tx.CommandMission(id, Control{Action: "scale", Revision: 1, Generation: 1, Proposed: 100, Text: "more tests"})
		return err
	})
	d := inspect(t, s, p, id)
	a := d.Decisions[0]
	mustWrite(t, s, p, func(tx *Tx) error {
		if _, err := tx.Respond(a.ID, Response{Accept: true, Digest: "different"}); !errors.Is(err, ErrConflict) {
			t.Fatal("edited approval")
		}
		_, err := tx.CommandMission(id, Control{Action: "steer", Revision: 1, Generation: 1, Text: "New plan"})
		return err
	})
	mustWrite(t, s, p, func(tx *Tx) error {
		if _, err := tx.Respond(a.ID, Response{Accept: true, Digest: a.Digest}); !errors.Is(err, ErrConflict) {
			t.Fatal("stale grant")
		}
		return nil
	})
	team := []Assignment{}
	for i := range 18 {
		team = append(team, Assignment{fmt.Sprint("worker", i), "analyst", "compare data"})
	}
	complete(t, s, take(t, s, p, 0), Action{Kind: "fork", Team: team}, 0)
	makeMission(t, s, p, 500, false)
	for range 16 {
		take(t, s, p, 0)
	}
	if _, err := s.Claim(t.Context(), p.Scope, quote(0)); !errors.Is(err, ErrIdle) {
		t.Fatal("split limit", err)
	}
}
func TestPrivateThreadAndQuarantine(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	other := Principal{p.Scope, "sam"}
	reviewer := Principal{p.Scope, "zoe"}
	var th, postID, pub string
	mustWrite(t, s, other, func(tx *Tx) error {
		r, err := tx.CreateThread(NewThread{Title: "Hidden", Private: true})
		if err != nil {
			return err
		}
		th = r.ID
		if _, err = tx.Post(th, NewPost{Intent: "result", Text: "secret", AllowAgents: true}); !errors.Is(err, ErrDenied) {
			t.Fatal(err)
		}
		_, err = tx.Post(th, NewPost{Intent: "result", Text: "private"})
		return err
	})
	mustWrite(t, s, reviewer, func(tx *Tx) error {
		rows, err := tx.Board("", "case")
		if len(rows) != 0 || tx.Head() != 0 || len(tx.Events("", 0, 500)) != 0 {
			t.Fatal("leaked private metadata")
		}
		return err
	})
	mustWrite(t, s, p, func(tx *Tx) error {
		rows, err := tx.Board("", "")
		if err != nil || len(rows) != 0 {
			t.Fatal("implicit inspection")
		}
		if rows, err = tx.Board("", "case"); err != nil || len(rows) != 1 {
			t.Fatal("no audited admin access")
		}
		_, err = tx.GrantReview(th, reviewer.User, "case001")
		return err
	})
	mustWrite(t, s, reviewer, func(tx *Tx) error {
		rows, err := tx.Board("private", "case001")
		if err != nil || len(rows) != 1 {
			t.Fatal("reviewer denied")
		}
		if _, err = tx.Post(th, NewPost{Intent: "finding", Text: "write"}); !errors.Is(err, ErrMissing) {
			t.Fatal("reviewer wrote")
		}
		tx.Now = tx.Now.Add(61 * time.Minute)
		rows, err = tx.Board("private", "case001")
		if err != nil || len(rows) != 0 {
			t.Fatal("expired reviewer allowed")
		}
		return nil
	})
	mustWrite(t, s, p, func(tx *Tx) error {
		r, err := tx.CreateThread(NewThread{Title: "Open"})
		if err != nil {
			return err
		}
		pub = r.ID
		r, err = tx.Post(pub, NewPost{Intent: "finding", Text: "untrusted claim", AllowAgents: true})
		postID = r.ID
		return err
	})
	id := makeMission(t, s, p, 100, true)
	j := take(t, s, p, 1)
	if len(j.Posts) != 1 || j.Posts[0].ID != postID {
		t.Fatal("context eligibility", j.Posts)
	}
	mustWrite(t, s, p, func(tx *Tx) error { _, err := tx.Hold(postID, "withdrawal"); return err })
	d := inspect(t, s, p, id)
	if d.Mission.State != "paused" || !slices.Contains(d.Mission.Context, postID) {
		t.Fatal("release not stopped", d.Mission)
	}
	err := s.Complete(t.Context(), j, Outcome{Action: Action{Kind: "deliver", Text: "bad result"}, Charge: 1})
	if !errors.Is(err, ErrStale) {
		t.Fatal("quarantine missed late release")
	}
}
func TestRollingLimits(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	makeMission(t, s, p, 100, false)
	q := func(Scope, Mission, Task) (Quote, error) {
		return Quote{MaxCost: 1, Provider: "mock", Account: "test", Tokens: 3000, RequestsPerMinute: 4, TokensPerMinute: 3001, Concurrent: 2}, nil
	}
	j, err := s.Claim(t.Context(), p.Scope, q)
	if err != nil {
		t.Fatal(err)
	}
	complete(t, s, j, Action{Kind: "note", Text: "check complete"}, 1)
	if _, err = s.Claim(t.Context(), p.Scope, q); !errors.Is(err, ErrIdle) {
		t.Fatal("rate limit missed", err)
	}
}

func TestCurrentOnlyPause(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := makeMission(t, s, p, 100, false)
	job := take(t, s, p, 1)
	current := Control{Action: "pause", Revision: job.Mission.Revision, Generation: job.Mission.Generation, CurrentOnly: true}
	run := func(user string, c Control, want error) {
		t.Helper()
		who := Principal{Scope: p.Scope, User: user}
		err := s.Intervene(t.Context(), who, func(tx *Tx) error {
			_, err := tx.CommandMission(id, c)
			return err
		})
		if !errors.Is(err, want) {
			t.Fatalf("%s %+v got %v, want %v", user, c, err, want)
		}
	}
	run("sam", current, ErrDenied)
	for _, action := range []string{"resume", "stop", "steer", "scale", "budget", "clarify"} {
		bad := current
		bad.Action = action
		run(p.User, bad, ErrInvalid)
	}
	stale := current
	stale.Revision--
	run(p.User, stale, ErrConflict)
	stale = current
	stale.Generation--
	run(p.User, stale, ErrConflict)
	if err := s.Renew(t.Context(), job); err != nil {
		t.Fatal("failed pause affected work", err)
	}
	run(p.User, current, nil)
	if err := s.Renew(t.Context(), job); !errors.Is(err, ErrStale) {
		t.Fatal("lease survived pause", err)
	}
	m := inspect(t, s, p, id).Mission
	if m.State != "paused" || m.Generation != current.Generation+1 {
		t.Fatal("bad pause", m.State, m.Generation)
	}
	paused := current
	paused.Generation = m.Generation
	run(p.User, paused, ErrConflict)
	resume := Control{Action: "resume", Revision: m.Revision, Generation: m.Generation}
	run(p.User, resume, ErrInvalid)
	// Closing a lease fences the result. Its final price is still owed.
	if err := s.Complete(t.Context(), job, Outcome{Action: Action{Kind: "report", Text: "late"}, Charge: 1}); !errors.Is(err, ErrStale) {
		t.Fatal("late settlement", err)
	}
	run(p.User, resume, nil)
	run(p.User, current, ErrConflict)
	if m := inspect(t, s, p, id).Mission; m.State != "running" {
		t.Fatal("old pause crossed resume", m.State)
	}
	// Preserve the emergency control even from a stale page.
	current.CurrentOnly = false
	run(p.User, current, nil)
	if m := inspect(t, s, p, id).Mission; m.State != "paused" {
		t.Fatal("manual pause failed", m.State)
	}
}
