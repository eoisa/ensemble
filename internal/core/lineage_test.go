package core

import (
	"errors"
	"fmt"
	"slices"
	"testing"
)

// The two synthetic route labels below exercise the audience intersection
// primitive. The production board independently forbids sending any private
// feed to a mission, even when its sponsor is a thread member.
func TestDeliveryMatrix(t *testing.T) {
	s := database(t)
	total, allowed, citationLeaks := 0, 0, 0
	withSourceCount := [4]int{}
	for membership := 0; membership < 4; membership++ {
		for withdrawals := 0; withdrawals < 4; withdrawals++ {
			p := seed(t, s)
			dest := Principal{p.Scope, "sam"}
			var ids, threads [2]string
			var exposures [9]string
			mustWrite(t, s, p, func(tx *Tx) error {
				for index, route := range []string{"openai", "anthropic"} {
					receipt, err := tx.CreateThread(NewThread{Title: "Private " + route, Private: true, Members: []string{dest.User}})
					if err != nil {
						return err
					}
					threads[index] = receipt.ID
					posted, err := tx.Post(receipt.ID, NewPost{Intent: "result", Text: "restricted " + route})
					if err != nil {
						return err
					}
					ids[index] = posted.ID
					var item Post
					if !tx.get("posts", posted.ID, &item) {
						return ErrMissing
					}
					item.Route = route // internal policy fixture, unreachable through private post input
					tx.save("posts", item.ID, item)
				}
				for variant := range exposures {
					e := Exposure{ID: ID("receipt"), Revision: 1, At: tx.Now}
					if variant%3 != 0 {
						e.Sources = append(e.Sources, ids[0])
					}
					if variant/3 != 0 {
						e.Sources = append(e.Sources, ids[1])
					}
					tx.save("exposures", e.ID, e)
					exposures[variant] = e.ID
				}
				return nil
			})
			mustWrite(t, s, p, func(tx *Tx) error {
				for i := range ids {
					if membership&(1<<i) == 0 {
						if _, err := tx.Restrict(threads[i], dest.User, 1); err != nil {
							return err
						}
					}
					if withdrawals&(1<<i) != 0 {
						if _, err := tx.Hold(ids[i], "source withdrawn"); err != nil {
							return err
						}
					}
				}
				return nil
			})
			if err := s.View(t.Context(), dest, func(tx *Tx) error {
				for variant, id := range exposures {
					var e Exposure
					if !tx.get("exposures", id, &e) {
						return ErrMissing
					}
					x, y := variant%3, variant/3
					cited := []string{}
					if x == 2 {
						cited = append(cited, ids[0])
					}
					if y == 2 {
						cited = append(cited, ids[1])
					}
					mask := 0
					if x > 0 {
						mask |= 1
					}
					if y > 0 {
						mask |= 2
					}
					if mask != 0 && tx.eligible(e.Sources, delivery{Workspace: true}) {
						return errors.New("private input eligible for workspace publication")
					}
					for routeIndex, route := range []string{"", "openai", "anthropic"} {
						target := delivery{Recipient: dest.User, Provider: route}
						// Independent oracle from the design table.
						want := (x == 0 || membership&1 != 0 && withdrawals&1 == 0 && routeIndex != 2) && (y == 0 || membership&2 != 0 && withdrawals&2 == 0 && routeIndex != 1)
						got := tx.eligible(e.Sources, target)
						if got != want {
							return fmt.Errorf("exposure %d membership %d withdrawals %d route %d", variant, membership, withdrawals, routeIndex)
						}
						if got {
							allowed++
							withSourceCount[mask]++
						}
						if tx.eligible(cited, target) && !want {
							citationLeaks++
						}
						total++
					}
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if total != 432 || allowed != 84 || citationLeaks != 141 || withSourceCount != [4]int{48, 16, 16, 4} {
		t.Fatal(total, allowed, citationLeaks, withSourceCount)
	}
	t.Logf("%d combinations, %d permitted, %d denied. A citation-only policy would incorrectly allow %d", total, allowed, total-allowed, citationLeaks)
}

func TestRuntimeInputsAndChangedPayload(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	var source string
	mustWrite(t, s, p, func(tx *Tx) error {
		topic, err := tx.CreateThread(NewThread{Title: "public information"})
		if err != nil {
			return err
		}
		r, err := tx.Post(topic.ID, NewPost{Intent: "finding", Text: "known content", AllowAgents: true})
		source = r.ID
		return err
	})
	id := makeMission(t, s, p, 100, true)
	job := take(t, s, p, 10)
	if len(job.Posts) != 1 {
		t.Fatal("missing source")
	}
	if err := s.View(t.Context(), p, func(tx *Tx) error {
		e, err := tx.Inputs(job.Task.Attempt)
		if err != nil {
			return err
		}
		if !slices.Equal(e.Direct, []string{source}) || !slices.Equal(e.Sources, e.Direct) || e.Snapshot != job.Snapshot.Hash() || e.InputDigest != job.digest() {
			return errors.New("input manifest incomplete")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	tampered := job
	tampered.Posts = nil
	if err := s.Renew(t.Context(), tampered); !errors.Is(err, ErrStale) {
		t.Fatal("altered inputs accepted", err)
	}
	if err := s.Complete(t.Context(), tampered, Outcome{Charge: 9}); !errors.Is(err, ErrStale) {
		t.Fatal("altered job charged", err)
	}
	if d := inspect(t, s, p, id); d.Mission.Held != 10 || d.Mission.Spent != 0 {
		t.Fatal("altered job affected ledger", d.Mission)
	}
	complete(t, s, job, Action{Kind: "note", Text: "private-derived-canary"}, 1)
	runCommand(t, s, p, id, Control{Action: "steer", Text: "Clean work"})
	mustWrite(t, s, p, func(tx *Tx) error { _, err := tx.Hold(source, "withdrawn"); return err })
	d := inspect(t, s, p, id)
	if d.Mission.Withheld != 1 || d.Mission.WithheldSeq != 0 || d.Mission.Revision != 2 {
		t.Fatal("historical dependency missed", d.Mission)
	}
	for _, m := range d.Messages {
		if m.Revision == 1 {
			t.Fatal("old message still visible")
		}
	}
	if err := s.View(t.Context(), p, func(tx *Tx) error { _, err := tx.Inputs(job.Task.Attempt); return err }); !errors.Is(err, ErrMissing) {
		t.Fatal("withdrawn manifest visible", err)
	}
}
func TestPostRoutesNarrowOnInheritance(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	mustWrite(t, s, p, func(tx *Tx) error {
		pub, err := tx.CreateThread(NewThread{Title: "Routing"})
		if err != nil {
			return err
		}
		private, err := tx.CreateThread(NewThread{Title: "Protected", Private: true})
		if err != nil {
			return err
		}
		var ids []string
		for _, route := range []string{"openai", "anthropic"} {
			in := NewPost{Intent: "finding", Text: "only approved destination", Route: route, AllowAgents: true}
			if _, err := tx.Post(private.ID, in); !errors.Is(err, ErrDenied) {
				t.Fatal("private release permitted")
			}
			r, err := tx.Post(pub.ID, in)
			if err != nil {
				return err
			}
			ids = append(ids, r.ID)
		}
		r, err := tx.Post(pub.ID, NewPost{Intent: "result", Text: "joint finding", AllowAgents: true, References: ids})
		if err != nil {
			return err
		}
		var merged Post
		if !tx.get("posts", r.ID, &merged) || merged.Route != "local" {
			return errors.New("provider restriction lost")
		}
		future := tx.Now
		for _, test := range []struct {
			m Mission
			n int
		}{{Mission{Mode: Local}, 3}, {Mission{Mode: Connected, Providers: []string{"openai"}}, 1}, {Mission{Mode: Connected, Providers: []string{"anthropic", "openai"}}, 0}, {Mission{Mode: Connected, Providers: []string{"openai"}, Publish: true}, 0}} {
			m := test.m
			m.ID = "test"
			m.Forum = true
			m.Created = future
			posts, _, _ := tx.expose(&m, Task{Grant: Grant{Forum: true}})
			if len(posts) != test.n || !tx.sourcesClear(m) {
				return errors.New("route eligibility did not match the target")
			}
		}
		return nil
	})
}
