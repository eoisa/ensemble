package core

import (
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/eoisa/isa-harness/internal/project"
	"github.com/eoisa/isa-harness/internal/workset"
)

// The sample policy never grants real access. Compare it and its separately
// supplied table with actual membership, session, thread and database checks.
func TestPrivatePolicyAgainstStore(t *testing.T) {
	s := database(t)
	f, err := os.Open("../../web/public/private-policy.ndjson")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	set, err := workset.Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	m := set.Manifest()
	table, err := set.Matrix().Compile(m)
	if err != nil {
		t.Fatal(err)
	}
	policy, err := table.CompilePolicy(set.Source())
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	active, peer, disabled := seed(t, s), seed(t, s), seed(t, s)
	users := []string{"bot", "sam", "zoe", "alex"}
	t0 := time.Now().UTC().Truncate(time.Second)
	tick := func(n int64) time.Time { return t0.Add(time.Duration(n) * time.Second) }
	binding := Digest([]byte("login"))
	session := func(name string, n int64) string { return Digest([]byte(fmt.Sprintf("test-%s-%d", name, n))) }
	for _, u := range users {
		mustWrite(t, s, Principal{active.Scope, u}, func(tx *Tx) error {
			for n := int64(1); n <= 4; n++ {
				tx.Now = tick(n).Add(-8 * time.Hour)
				err := tx.StartSession(session(u, n), binding, tx.Actor.Role)
				if u == "bot" {
					if !errors.Is(err, ErrDenied) {
						t.Fatal("interactive service login", err)
					}
				} else if err != nil {
					return err
				}
			}
			return nil
		})
	}
	// A separate administrator owns the threads and creates the reviewer grants.
	owner := Principal{active.Scope, "owner"}
	if err = s.Provision(ctx, active.Scope, Workspace{ID: active.Space, Budget: 100, MaxWorkers: 10}, []Member{{ID: owner.User, Name: "Owner", Role: "admin"}}); err != nil {
		t.Fatal(err)
	}
	threads := [5][2]string{}
	mustWrite(t, s, owner, func(tx *Tx) error {
		for n := int64(1); n <= 4; n++ {
			for j, people := range [][]string{nil, {"sam", "zoe", "alex"}} {
				tx.Now = tick(n).Add(-time.Hour)
				opened, e := tx.CreateThread(NewThread{Title: "Review example", Private: true, Members: people})
				if e != nil {
					return e
				}
				threads[n][j] = opened.ID
				if _, e = tx.GrantReview(opened.ID, "zoe", "record"); e != nil {
					return e
				}
			}
		}
		return nil
	})
	mustWrite(t, s, disabled, func(tx *Tx) error {
		for _, u := range users {
			person, ok := tx.member(u)
			if !ok {
				t.Fatal(u)
			}
			person.Suspended = true
			tx.save("members", u, person)
		}
		return tx.failure
	})
	total, allowed := 0, 0
	for n := 1; n <= m.Jobs; n++ {
		e, ok := set.Entry(n)
		if !ok {
			t.Fatal(n)
		}
		program := policy.Start()
		err := table.Walk(e, func(page *project.FunctionChecks) error {
			for _, test := range page.Cases {
				a := test.Args
				u := users[a[0].Value.(int64)]
				scope := active.Scope
				if !a[3].Value.(bool) {
					scope = disabled.Scope
				} else if !a[4].Value.(bool) {
					scope = peer.Scope
				}
				purpose := ""
				if a[2].Value.(bool) {
					purpose = "Authorized case review"
				}
				included := 0
				if a[1].Value.(bool) {
					included = 1
				}
				now, expires, until := a[5].Value.(int64), a[6].Value.(int64), a[7].Value.(int64)
				permitted := false
				err := s.Write(ctx, Principal{scope, u}, func(tx *Tx) error {
					tx.Now = tick(now)
					if err := tx.CheckSession(session(u, expires), binding, false); err != nil {
						if errors.Is(err, ErrSignIn) {
							return tx.failure
						}
						return err
					}
					var thread Thread
					if tx.get("threads", threads[until][included], &thread) {
						permitted = tx.access(thread, purpose)
					}
					return tx.failure
				})
				if !a[3].Value.(bool) {
					if !errors.Is(err, ErrDenied) {
						t.Fatal("suspended user", err)
					}
				} else if err != nil {
					return err
				}
				got, err := program.Decide(a)
				if err != nil || got != permitted || permitted != test.Expect.Value {
					t.Fatalf("inputs %v: policy %v store %v table %v err %v", a, got, permitted, test.Expect, err)
				}
				total++
				if got {
					allowed++
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if total != 4096 || allowed != 182 {
		t.Fatal(total, allowed)
	}
	t.Logf("Private access · %d cases · %d allowed · %d denied · policy, table and service agree", total, allowed, total-allowed)
}
