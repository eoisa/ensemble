package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// Equal timestamps, deep queues, a large withdrawal, current membership,
// a limited grant and an unrelated workspace all use the same read path.
func TestOversightPages(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	other := seed(t, s)
	reviewer := Principal{p.Scope, "zoe"}
	const n = 227
	var first, marker, privateThread, grant string
	var missions []string
	var expires time.Time
	name := func(prefix string, j int) string { return fmt.Sprintf("%s_%04d", prefix, j) }
	mustWrite(t, s, p, func(tx *Tx) error {
		for j := range 253 {
			missions = append(missions, name("mission", j))
		}
		for j := range n {
			id := name("case", j)
			thread := name("thread", j)
			post := name("post", j)
			th := Thread{ID: thread, Owner: p.User, Members: []string{p.User}, Private: j%2 == 0, Created: tx.Now}
			if j == 2 {
				th.Members = append(th.Members, reviewer.User)
			}
			tx.save("threads", thread, th)
			tx.save("posts", post, Post{ID: post, Author: p.User, Text: "private-source-marker", Intent: "finding", Thread: thread, Created: tx.Now})
			i := Incident{ID: id, Source: post, Reason: "Data requires review", Actor: p.User, State: "open", Missions: []string{}, Created: tx.Now}
			if j == 0 {
				first = id
				privateThread = thread
				i.Missions = missions
			}
			if j == InboxLimit-1 {
				marker = id
			}
			tx.save("incidents", id, i)
		}
		return tx.failure
	})
	check := func(tx *Tx, state string, open, closed int) []string {
		t.Helper()
		var ids []string
		after := ""
		for {
			part, err := tx.Cases(state, after)
			if err != nil || part.Open != open || part.Closed != closed || len(part.Items) > InboxLimit {
				t.Fatal("wrong summary", err, part.Open, part.Closed, len(part.Items), tx.failure)
			}
			raw, _ := json.Marshal(part)
			if len(raw) > 10000 || strings.Contains(string(raw), "private-source-marker") {
				t.Fatal("unbounded summary or source leaked")
			}
			for _, i := range part.Items {
				if i.State != state || len(i.Missions) > PreviewMissions || slices.Contains(ids, i.ID) {
					t.Fatal("unexpected case", i)
				}
				if i.ID == first {
					if i.Affected != len(missions) || !slices.Equal(i.Missions, missions[:PreviewMissions]) {
						t.Fatal("wrong preview", i)
					}
					if tx.Actor.ID == reviewer.User && (i.AccessUntil == nil || !i.AccessUntil.Equal(expires)) {
						t.Fatal("missing access boundary", i)
					}
				} else if i.AccessUntil != nil {
					t.Fatal("grant given to direct viewer")
				}
				ids = append(ids, i.ID)
			}
			if part.Next == "" {
				break
			}
			if len(part.Items) != InboxLimit || part.Next != ids[len(ids)-1] {
				t.Fatal("wrong cursor")
			}
			after = part.Next
		}
		if state == "open" && len(ids) != open || state == "closed" && len(ids) != closed {
			t.Fatal("lost items", len(ids))
		}
		return ids
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		ids := check(tx, "open", n, 0)
		if !slices.IsSorted(ids) || ids[0] != first || ids[n-1] != name("case", n-1) {
			t.Fatal("unstable order", ids)
		}
		for _, bad := range [][2]string{{"bogus", ""}, {"open", "bad id"}} {
			if _, err := tx.Cases(bad[0], bad[1]); !errors.Is(err, ErrInvalid) {
				t.Fatal(err)
			}
		}
		if _, err := tx.Cases("closed", first); !errors.Is(err, ErrMissing) {
			t.Fatal("marker crossed state", err)
		}
		for j := range 29 {
			tx.Now = tx.Now.Add(time.Second)
			if _, err := tx.Resolve(ids[2*j+1], "Reviewed"); err != nil {
				return err
			}
		}
		if _, err := tx.Cases("open", marker); !errors.Is(err, ErrMissing) {
			t.Fatal("marker not invalidated when resolved", err)
		}
		check(tx, "open", n-29, 29)
		closed := check(tx, "closed", n-29, 29)
		if closed[0] != ids[57] || closed[28] != ids[1] {
			t.Fatal("wrong resolution order", closed)
		}
		return tx.failure
	})
	for _, p := range []Principal{{p.Scope, "sam"}, {p.Scope, "bot"}} {
		mustWrite(t, s, p, func(tx *Tx) error {
			if cases, err := tx.Cases("open", ""); !errors.Is(err, ErrDenied) || cases.Open != 0 || len(cases.Items) != 0 {
				t.Fatal("case disclosure", err)
			}
			if g, err := tx.ReviewAccess(""); !errors.Is(err, ErrDenied) || g.Active != 0 {
				t.Fatal("grants disclosed", err)
			}
			return nil
		})
	}
	hidden := func(tx *Tx) error {
		if _, err := tx.Cases("open", first); !errors.Is(err, ErrMissing) {
			t.Fatal("privileged cursor", err)
		}
		if _, err := tx.IncidentMissions(first, missions[2]); !errors.Is(err, ErrMissing) {
			t.Fatal("privileged missions", err)
		}
		if tx.Scope == other.Scope {
			check(tx, "open", 0, 0)
		} else {
			check(tx, "open", n/2-29+1, 29)
		}
		return tx.failure
	}
	mustWrite(t, s, other, hidden)
	mustWrite(t, s, reviewer, hidden)
	mustWrite(t, s, p, func(tx *Tx) error {
		r, err := tx.GrantReview(privateThread, reviewer.User, "CHECK1")
		grant = r.ID
		expires = tx.Now.Add(time.Hour)
		return err
	})
	mustWrite(t, s, reviewer, func(tx *Tx) error {
		check(tx, "open", n/2-29+2, 29)
		after := ""
		var seen []string
		for {
			part, err := tx.IncidentMissions(first, after)
			if err != nil {
				return err
			}
			seen = append(seen, part.Items...)
			if part.Next == "" {
				break
			}
			after = part.Next
		}
		if !slices.Equal(seen, missions) {
			t.Fatal("withdrawal changed", len(seen))
		}
		if _, err := tx.IncidentMissions(first, "unrelated"); !errors.Is(err, ErrMissing) {
			t.Fatal(err)
		}
		tx.Now = expires
		return hidden(tx)
	})
	mustWrite(t, s, p, func(tx *Tx) error { _, err := tx.RevokeReview(grant, "Review complete"); return err })
	mustWrite(t, s, reviewer, hidden)
}

func TestReviewPages(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	other := seed(t, s)
	reviewer := Principal{p.Scope, "zoe"}
	const n = 231
	var expires time.Time
	var lastThread, first, deep string
	mustWrite(t, s, p, func(tx *Tx) error {
		expires = tx.Now.Add(time.Hour)
		for j := range n {
			topic := fmt.Sprintf("subject_%04d", j)
			id := fmt.Sprintf("review_%04d", j)
			tx.save("threads", topic, Thread{ID: topic, Private: true, Owner: p.User, Members: []string{p.User}, Created: tx.Now})
			g := Review{ID: id, Thread: topic, Approver: p.User, Reviewer: reviewer.User, Case: fmt.Sprintf("CASE%04d", j), Expires: expires}
			tx.save("reviews", id, g)
			if j == 0 {
				first = id
			}
			lastThread = topic
			deep = id
		}
		tx.save("reviews", "noise", Review{ID: "noise", Thread: lastThread, Reviewer: "not-zoe", Expires: expires})
		return tx.failure
	})
	mustWrite(t, s, reviewer, func(tx *Tx) error {
		var seen []string
		after := ""
		for {
			g, err := tx.ReviewAccess(after)
			if err != nil || g.Active != n || len(g.Items) > InboxLimit {
				t.Fatal("grants", err, g.Active, tx.failure)
			}
			for _, x := range g.Items {
				if x.Reviewer != tx.Actor.ID || slices.Contains(seen, x.ID) {
					t.Fatal(x)
				}
				seen = append(seen, x.ID)
			}
			if g.Next == "" {
				break
			}
			after = g.Next
		}
		if len(seen) != n || seen[0] != first || seen[n-1] != deep || !slices.IsSorted(seen) {
			t.Fatal("unstable grant order")
		}
		if _, err := tx.ReviewAccess("noise"); !errors.Is(err, ErrMissing) {
			t.Fatal(err)
		}
		b, err := tx.Forum(ForumQuery{Thread: lastThread, Purpose: "Inspect"})
		if err != nil || b.Discussion == nil || b.Discussion.AccessUntil == nil || !b.Discussion.AccessUntil.Equal(expires) {
			t.Fatal("deep access missing", err)
		}
		tx.Now = expires
		if _, err := tx.ReviewAccess(first); !errors.Is(err, ErrMissing) {
			t.Fatal("expiry failed", err)
		}
		if got, err := tx.ReviewAccess(""); err != nil || got.Active != 0 || len(got.Items) != 0 {
			t.Fatal("stale grants", err, got)
		}
		return tx.failure
	})
	mustWrite(t, s, other, func(tx *Tx) error {
		if _, err := tx.ReviewAccess(deep); !errors.Is(err, ErrMissing) {
			t.Fatal(err)
		}
		return tx.failure
	})
	mustWrite(t, s, p, func(tx *Tx) error {
		if g, err := tx.ReviewAccess(""); err != nil || g.Active != n+1 {
			t.Fatal("admin count", err, g.Active)
		}
		if _, err := tx.RevokeReview(deep, "Investigation closed"); err != nil {
			return err
		}
		for range 2 {
			if _, err := tx.GrantReview(lastThread, reviewer.User, "REVISION"); err != nil {
				return err
			}
		}
		if g, err := tx.ReviewAccess(""); err != nil || g.Active != n+1 {
			t.Fatal("duplicate access", err, g.Active)
		}
		return tx.failure
	})
	mustWrite(t, s, reviewer, func(tx *Tx) error {
		if _, err := tx.ReviewAccess(deep); !errors.Is(err, ErrMissing) {
			t.Fatal("revoked cursor", err)
		}
		if g, err := tx.ReviewAccess(""); err != nil || g.Active != n {
			t.Fatal("renewal not reflected", err, g.Active)
		}
		return tx.failure
	})
}
