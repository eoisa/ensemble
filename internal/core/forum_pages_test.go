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

// Seed older material directly to avoid changing rate limits or waiting
// hours for an archive. All queries and access changes use ordinary actors.
func TestSearchWholeForum(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	member := Principal{p.Scope, "sam"}
	var first Thread
	var hidden, target string
	const needle = "Ångström_100%"
	const topics = 227
	const messages = 135
	mustWrite(t, s, p, func(tx *Tx) error {
		base := tx.Now.Add(-48 * time.Hour)
		for i := range topics {
			th := Thread{ID: ID("thread"), Owner: p.User, Title: fmt.Sprintf("Topic %d", i), Revision: 1, Members: []string{p.User}, Created: base.Add(time.Duration(i) * time.Minute)}
			if i == 0 {
				first = th
			}
			tx.save("threads", th.ID, th)
		}
		for i := range messages {
			post := Post{ID: ID("post"), Thread: first.ID, Author: p.User, Intent: "challenge", Text: fmt.Sprintf("Record %d", i), Created: base.Add(time.Duration(i) * time.Second)}
			if i == 0 {
				post.Text += " " + needle
				target = post.ID
			}
			if i == 1 {
				post.Text += " hidden-marker"
				post.Held = true
				post.Label = "hidden-label"
				post.References = []string{target}
				hidden = post.ID
			}
			tx.save("posts", post.ID, post)
		}
		// Force cursor ties in both tables.
		tx.exec("UPDATE ensemble.threads SET accepted_at=(data->>'created')::timestamptz WHERE tenant=$1", p.Tenant)
		tx.exec("UPDATE ensemble.posts SET accepted_at=$1 WHERE tenant=$2 AND id<>$3", base.Add(time.Hour), p.Tenant, target)
		return nil
	})
	if err := s.View(t.Context(), member, func(tx *Tx) error {
		f, err := tx.Forum(ForumQuery{Search: "ÅNGSTRÖM_100%"})
		if err != nil || len(f.Topics) != 1 || f.Topics[0].Count != messages || f.Discussion == nil || len(f.Discussion.Posts) != 1 || f.Discussion.Posts[0].ID != target {
			t.Fatal("old warning", f, err)
		}
		for _, query := range []string{"Ångström_101%", "_100%%", "hidden-marker", "hidden-label"} {
			f, err = tx.Forum(ForumQuery{Search: query})
			if err != nil || len(f.Topics) > 0 || f.Next != "" || f.Discussion != nil {
				t.Fatal("redaction or literal match", f, err)
			}
		}
		q := ForumQuery{}
		seen := map[string]bool{}
		for {
			f, err = tx.Forum(q)
			if err != nil || len(f.Topics) > TopicLimit || f.Discussion == nil || len(f.Discussion.Posts) > PostLimit {
				t.Fatal(f, err)
			}
			for _, v := range f.Topics {
				if seen[v.Thread.ID] {
					t.Fatal("repeated topic")
				}
				seen[v.Thread.ID] = true
			}
			if f.Next == "" {
				break
			}
			q.After = f.Next
		}
		if len(seen) != topics {
			t.Fatal("missing topic", len(seen))
		}
		seen = map[string]bool{}
		q = ForumQuery{Thread: first.ID}
		for {
			f, err = tx.Forum(q)
			if err != nil || f.Discussion == nil || len(f.Discussion.Posts) > PostLimit || f.Discussion.Thread.ID != first.ID {
				t.Fatal(f, err)
			}
			for _, v := range f.Discussion.Posts {
				if seen[v.ID] {
					t.Fatal("repeated post")
				}
				if v.ID == hidden && (v.Text != "[Withheld for review]" || len(v.References) > 0 || v.Label != "") {
					t.Fatal("incomplete redaction")
				}
				seen[v.ID] = true
			}
			if f.Older == "" {
				break
			}
			q.Before = f.Older
		}
		if len(seen) != messages {
			t.Fatal("missing post", len(seen))
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		for _, term := range []string{"hidden-marker", "nothing-under-this-name"} {
			f, err := tx.Forum(ForumQuery{Search: term, Purpose: "Review aged evidence"})
			if err != nil || (f.Discussion == nil) != (term != "hidden-marker") {
				t.Fatal(f, err)
			}
		}
		receipts := tx.Events("", 0, 500)
		if len(receipts) != 2 || receipts[0].Kind != "private.searched" || receipts[1].Kind != "private.searched" {
			t.Fatal(receipts)
		}
		raw, _ := json.Marshal(receipts)
		if strings.Contains(string(raw), "hidden-marker") || strings.Contains(string(raw), "nothing-under") {
			t.Fatal("search terms entered audit log")
		}
		return nil
	})
}
func TestForumPageAuthority(t *testing.T) {
	s := database(t)
	owner := seed(t, s)
	member := Principal{owner.Scope, "sam"}
	reviewer := Principal{owner.Scope, "zoe"}
	other := seed(t, s)
	var thread, post, public string
	mustWrite(t, s, owner, func(tx *Tx) error {
		a, err := tx.CreateThread(NewThread{Title: "Public"})
		if err != nil {
			return err
		}
		public = a.ID
		b, err := tx.CreateThread(NewThread{Title: "Restricted", Private: true, Members: []string{member.User}})
		if err != nil {
			return err
		}
		thread = b.ID
		c, err := tx.Post(b.ID, NewPost{Intent: "result", Text: "private-canary"})
		if err != nil {
			return err
		}
		post = c.ID
		_, err = tx.GrantReview(b.ID, reviewer.User, "case-09")
		return err
	})
	check := func(tx *Tx, purpose string, want bool) error {
		f, err := tx.Forum(ForumQuery{Search: "private-canary", Purpose: purpose, Thread: thread})
		if err != nil {
			return err
		}
		if (f.Discussion != nil) != want || (len(f.Topics) > 0) != want {
			t.Fatal("incorrect audience", tx.Actor, f, want)
		}
		if !want {
			raw, _ := json.Marshal(f)
			for _, value := range []string{post, thread, "private-canary", "Restricted"} {
				if strings.Contains(string(raw), value) {
					t.Fatal("leaked private material")
				}
			}
			if _, err = tx.Forum(ForumQuery{After: thread, Purpose: purpose}); !errors.Is(err, ErrMissing) {
				t.Fatal("unauthorized marker", err)
			}
		}
		return nil
	}
	mustWrite(t, s, member, func(tx *Tx) error { return check(tx, "", true) })
	mustWrite(t, s, reviewer, func(tx *Tx) error {
		if err := check(tx, "", false); err != nil {
			return err
		}
		if err := check(tx, "inspect report", true); err != nil {
			return err
		}
		audit := tx.Events("", 0, 50)
		if !slices.ContainsFunc(audit, func(e Event) bool {
			return e.Kind == "private.inspected" && e.Subject == thread && strings.Contains(e.Detail, "case-09")
		}) {
			t.Fatal("missing case-specific receipt")
		}
		tx.Now = tx.Now.Add(time.Hour)
		return check(tx, "inspect report", false)
	})
	mustWrite(t, s, owner, func(tx *Tx) error {
		if _, err := tx.Forum(ForumQuery{Thread: public, Before: post}); !errors.Is(err, ErrMissing) {
			t.Fatal("foreign post marker", err)
		}
		_, err := tx.Restrict(thread, member.User, 1)
		return err
	})
	mustWrite(t, s, member, func(tx *Tx) error { return check(tx, "", false) })
	mustWrite(t, s, other, func(tx *Tx) error { return check(tx, "audit", false) })
}
