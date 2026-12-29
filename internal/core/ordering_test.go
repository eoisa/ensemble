package core

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// Each schedule starts with a new persisted workspace. Uppercase A/B denote
// independent read snapshots, lowercase a/b their later commits. The scheduler
// must enforce live policy at commit even if a snapshot was favorable.
type schedule func(*testing.T, *Store, Principal, string) bool

func TestPersistedInterleavings(t *testing.T) {
	s := database(t)
	cases := []struct {
		name, events string
		precedes     []string
		count, legal int
		run          schedule
	}{
		{"approval", "AERS", nil, 24, 3, approvalOrder},
		{"last_unit", "AaBb", []string{"Aa", "Bb"}, 6, 6, budgetOrder},
		{"expired", "EXNO", []string{"EXN"}, 4, 4, expiryOrder},
		{"effect", "AaBb", []string{"Aa", "Bb"}, 6, 6, effectOrder},
		{"private_queue", "EDRH", []string{"ED"}, 12, 2, privateOrder},
		{"delegation", "CUPR", []string{"CU"}, 12, 2, ancestorOrder},
		{"last_slot", "AaBbP", []string{"Aa", "Bb"}, 30, 14, slotOrder},
	}
	total := 0
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			count, legal := 0, 0
			var walk func(string, string)
			walk = func(path, remaining string) {
				if remaining != "" {
					for i := range remaining {
						walk(path+remaining[i:i+1], remaining[:i]+remaining[i+1:])
					}
					return
				}
				for _, pair := range c.precedes {
					prior := -1
					for i := range pair {
						j := strings.IndexByte(path, pair[i])
						if j < prior {
							return
						}
						prior = j
					}
				}
				count++
				t.Run(path, func(t *testing.T) {
					if c.run(t, s, seed(t, s), path) {
						legal++
					}
				})
			}
			walk("", c.events)
			total += count
			if count != c.count || legal != c.legal {
				t.Errorf("%d orders, %d legal actions, expected %d and %d", count, legal, c.count, c.legal)
			}
		})
	}
	if total != 94 {
		t.Fatalf("expected 94 orders, got %d", total)
	}
}
func runCommand(t *testing.T, s *Store, p Principal, id string, c Control) {
	t.Helper()
	mustWrite(t, s, p, func(tx *Tx) error {
		m, err := tx.Mission(id)
		if err != nil {
			return err
		}
		c.Revision, c.Generation = m.Revision, m.Generation
		_, err = tx.CommandMission(id, c)
		return err
	})
}
func admission(t *testing.T, s *Store, p Principal, amount int64) bool {
	t.Helper()
	_, err := s.Claim(t.Context(), p.Scope, quote(amount))
	if err == nil {
		return true
	}
	if !errors.Is(err, ErrIdle) {
		t.Fatal(err)
	}
	return false
}
func approvalOrder(t *testing.T, s *Store, p Principal, order string) bool {
	id := makeMission(t, s, p, 100, false)
	approved, revoked, admitted := false, false, false
	for _, op := range order {
		switch op {
		case 'A':
			if revoked {
				continue
			}
			runCommand(t, s, p, id, Control{Action: "budget", Proposed: 200, Text: "authorize a larger job"})
			d := inspect(t, s, p, id).Decisions[0]
			mustWrite(t, s, p, func(tx *Tx) error { _, err := tx.Respond(d.ID, Response{Accept: true, Digest: d.Digest}); return err })
			approved = true
		case 'E':
			if revoked {
				continue
			}
			runCommand(t, s, p, id, Control{Action: "steer", Text: "materially different job"})
			approved = false
		case 'R':
			runCommand(t, s, p, id, Control{Action: "stop"})
			revoked = true
		case 'S':
			admitted = admission(t, s, p, 150)
			if admitted != (approved && !revoked) {
				t.Fatalf("authority mismatch with order %s", order)
			}
		}
	}
	return admitted
}
func forkWorkers(t *testing.T, s *Store, p Principal, n int) string {
	id := makeMission(t, s, p, 100, false)
	team := make([]Assignment, n)
	for i := range team {
		team[i] = Assignment{fmt.Sprintf("worker-%d", i), "analyst", "check one partition"}
	}
	complete(t, s, take(t, s, p, 0), Action{Kind: "fork", Team: team}, 0)
	return id
}
func budgetOrder(t *testing.T, s *Store, p Principal, order string) bool {
	id := forkWorkers(t, s, p, 2)
	used := 0
	possible := map[rune]bool{}
	for _, op := range order {
		switch op {
		case 'A', 'B':
			m := inspect(t, s, p, id).Mission
			possible[op+32] = m.Held+m.Spent < m.Budget
		case 'a', 'b':
			if possible[op] && admission(t, s, p, 100) {
				used++
			}
		}
	}
	d := inspect(t, s, p, id)
	if used != 1 || d.Mission.Held != 100 {
		t.Fatal("last unit overbooked or wasted", used, d.Mission.Held)
	}
	return used == 1
}
func expiryOrder(t *testing.T, s *Store, p Principal, order string) bool {
	id := forkWorkers(t, s, p, 1)
	stale := take(t, s, p, 10)
	var replacement Job
	accepted := ""
	for _, op := range order {
		switch op {
		case 'E':
			if accepted != "" {
				continue
			}
			mustWrite(t, s, p, func(tx *Tx) error {
				x := stale.Task
				x.Until = tx.Now.Add(-time.Second)
				tx.putTask(&x)
				return nil
			})
		case 'X':
			if accepted == "" {
				replacement = take(t, s, p, 10)
				if replacement.Task.Epoch <= stale.Task.Epoch {
					t.Fatal("replacement epoch")
				}
			}
		case 'N':
			if accepted == "" {
				complete(t, s, replacement, Action{Kind: "report", Text: "fresh"}, 0)
				accepted = "fresh"
			}
		case 'O':
			err := s.Complete(t.Context(), stale, Outcome{Action: Action{Kind: "report", Text: "old"}})
			if order[0] == 'O' && err == nil {
				accepted = "old"
			} else if !errors.Is(err, ErrStale) {
				t.Fatal("expired worker accepted", err)
			}
		}
	}
	d := inspect(t, s, p, id)
	if len(d.Artifacts) != 1 || d.Artifacts[0].Body != accepted || d.Mission.Held != 0 {
		t.Fatal("incorrect committed result", accepted, d.Artifacts)
	}
	return true
}
func publicationFixture(t *testing.T, s *Store, p Principal) string {
	id := makeMission(t, s, p, 100, false)
	mustWrite(t, s, p, func(tx *Tx) error {
		m, err := tx.Mission(id)
		if err != nil {
			return err
		}
		m.State = "publishing"
		tx.putMission(&m)
		a := Artifact{ID: ID("patch"), Mission: id, Revision: 1, Kind: "patch", Author: "builder", Base: "base", Hash: "candidate", Created: tx.Now}
		v := Artifact{ID: ID("verdict"), Mission: id, Revision: 1, Kind: "verdict", Author: "checker", Verifies: a.ID, Base: a.Base, Hash: a.Hash, Passed: true, Created: tx.Now}
		tx.save("artifacts", a.ID, a, id)
		tx.save("artifacts", v.ID, v, id)
		e := Effect{ID: ID("effect"), Mission: id, Revision: 1, State: "pending", Target: "1.branch", Artifact: a.ID, Verdict: v.ID}
		tx.save("effects", e.ID, e, id)
		return nil
	})
	return id
}
func effectOrder(t *testing.T, s *Store, p Principal, order string) bool {
	id := publicationFixture(t, s, p)
	possible := map[rune]bool{}
	released := 0
	for _, op := range order {
		switch op {
		case 'A', 'B':
			possible[op+32] = inspect(t, s, p, id).Effects[0].State == "pending"
		case 'a', 'b':
			if possible[op] {
				d, err := s.NextEffect(t.Context(), p.Scope)
				if errors.Is(err, ErrIdle) {
					continue
				}
				if err != nil || d.Reconcile {
					t.Fatal("unexpected effect result", err)
				}
				if err = s.AuthorizeRelease(t.Context(), d); err != nil {
					t.Fatal(err)
				}
				released++
			}
		}
	}
	if released != 1 {
		t.Fatal("duplicate or dropped release", released)
	}
	return released == 1
}
func privateOrder(t *testing.T, s *Store, p Principal, order string) bool {
	reader := Principal{p.Scope, "sam"}
	var th, post string
	mustWrite(t, s, p, func(tx *Tx) error {
		r, err := tx.CreateThread(NewThread{Title: "restricted", Private: true, Members: []string{reader.User}})
		if err != nil {
			return err
		}
		th = r.ID
		r, err = tx.Post(th, NewPost{Intent: "result", Text: "unique-canary"})
		post = r.ID
		return err
	})
	visible := func() bool {
		found := false
		mustWrite(t, s, reader, func(tx *Tx) error {
			d, err := tx.Board("unique-canary", "")
			found = len(d) > 0
			return err
		})
		return found
	}
	queued, delivered, revoked := false, false, false
	for _, op := range order {
		switch op {
		case 'E':
			queued = visible()
		case 'D':
			delivered = queued && visible()
			if delivered == revoked {
				t.Fatal("incorrect queued delivery")
			}
		case 'R':
			mustWrite(t, s, p, func(tx *Tx) error { _, err := tx.Restrict(th, reader.User, 1); return err })
			revoked = true
		case 'H':
			mustWrite(t, s, p, func(tx *Tx) error { _, err := tx.Hold(post, "invalid information"); return err })
			revoked = true
		}
	}
	return delivered
}
func ancestorOrder(t *testing.T, s *Store, p Principal, order string) bool {
	id := makeMission(t, s, p, 100, false)
	root := take(t, s, p, 0)
	complete(t, s, root, Action{Kind: "fork", Team: []Assignment{{"nested", "coordinator", "delegate"}}}, 0)
	parent := take(t, s, p, 0)
	used, revoked := false, false
	for _, op := range order {
		switch op {
		case 'P', 'R':
			node := parent.Task.ID
			if op == 'R' {
				node = root.Task.ID
			}
			mustWrite(t, s, p, func(tx *Tx) error {
				var task Task
				if !tx.get("tasks", node, &task) {
					return ErrMissing
				}
				task.State = "cancelled"
				tx.putTask(&task)
				return nil
			})
			revoked = true
		case 'C':
			err := s.Complete(t.Context(), parent, Outcome{Action: Action{Kind: "fork", Team: []Assignment{{"leaf", "researcher", "inspect"}}}})
			if revoked && !errors.Is(err, ErrStale) || !revoked && err != nil {
				t.Fatal("delegation used stale authority", err)
			}
		case 'U':
			used = admission(t, s, p, 0)
			if used == revoked {
				t.Fatal("admitted with revoked ancestor", id)
			}
		}
	}
	return used
}
func slotOrder(t *testing.T, s *Store, p Principal, order string) bool {
	id := forkWorkers(t, s, p, 17)
	for range 15 {
		take(t, s, p, 0)
	}
	possible := map[rune]bool{}
	admitted, paused := false, false
	for _, op := range order {
		switch op {
		case 'A', 'B':
			if err := s.View(t.Context(), p, func(tx *Tx) error {
				m, err := tx.Mission(id)
				if err != nil {
					return err
				}
				possible[op+32] = m.State == "running" && tx.slots(m)
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		case 'a', 'b':
			if possible[op] && admission(t, s, p, 0) {
				if admitted || paused {
					t.Fatal("overbooked or admitted after stop")
				}
				admitted = true
			}
		case 'P':
			runCommand(t, s, p, id, Control{Action: "pause"})
			paused = true
		}
	}
	return admitted
}

func TestSteerResetsApprovedBandsAndDoesNotRecycleReleasedReservations(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := makeMission(t, s, p, 100, false)
	for _, request := range []Control{{Action: "budget", Proposed: 500, Text: "more work"}, {Action: "scale", Proposed: 100, Text: "more tasks"}} {
		runCommand(t, s, p, id, request)
		for _, d := range inspect(t, s, p, id).Decisions {
			if d.State != "pending" {
				continue
			}
			mustWrite(t, s, p, func(tx *Tx) error { _, err := tx.Respond(d.ID, Response{Accept: true, Digest: d.Digest}); return err })
		}
	}
	j := take(t, s, p, 450)
	runCommand(t, s, p, id, Control{Action: "steer", Text: "unrelated work"})
	m := inspect(t, s, p, id).Mission
	if m.Slots != 16 || m.Held != 450 || m.Budget != 450 {
		t.Fatalf("old approval leaked or outstanding call forgotten: %+v", m)
	}
	if err := s.Complete(t.Context(), j, Outcome{Charge: 20}); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	m = inspect(t, s, p, id).Mission
	if m.Spent != 20 || m.Held != 0 || m.Budget != 100 {
		t.Fatal(m)
	}
	if admission(t, s, p, 81) {
		t.Fatal("recycled an expired authorization")
	}
}
