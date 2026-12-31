package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

func citePost(t *testing.T, tx *Tx, thread, kind, text string, refs ...string) string {
	t.Helper()
	r, err := tx.Post(thread, NewPost{Intent: kind, Text: text, References: refs})
	if err != nil {
		t.Fatal(err)
	}
	return r.ID
}

func TestChallengeHistory(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	member := Principal{p.Scope, "sam"}
	reviewer := Principal{p.Scope, "zoe"}
	var topic, source, challenge, child string
	mustWrite(t, s, member, func(tx *Tx) error {
		th, err := tx.CreateThread(NewThread{Title: "Cohort counts"})
		if err != nil {
			return err
		}
		topic = th.ID
		source = citePost(t, tx, topic, "finding", "An observed rate")
		a := citePost(t, tx, topic, "finding", "Copy A", source)
		b := citePost(t, tx, topic, "finding", "Copy B", source)
		child = citePost(t, tx, topic, "finding", "Twice repeated", a, b)
		repeated := citePost(t, tx, topic, "finding", "repeated", a, a)
		h, err := tx.Claim(ClaimQuery{Post: repeated})
		if err != nil || len(h.Post.References) != 1 || len(h.Origins) != 1 || h.Origins[0].ID != source {
			t.Fatal("duplicate claims", h, err)
		}
		return nil
	})
	mustWrite(t, s, reviewer, func(tx *Tx) error {
		challenge = citePost(t, tx, topic, "challenge", "Challenge marker", source)
		return nil
	})
	for _, v := range []Principal{p, member, reviewer, Principal{p.Scope, "bot"}} {
		mustWrite(t, s, v, func(tx *Tx) error {
			h, err := tx.Claim(ClaimQuery{Post: child})
			if err != nil || len(h.Origins) != 1 || len(h.Citations) != 3 || h.Origins[0].ID != source || h.Origins[0].Challenges != "open" || !h.Limited || !h.Complete {
				t.Fatal("origin count", h, err)
			}
			if err = tx.releaseTrail(h.Post); !errors.Is(err, ErrInvalid) {
				t.Fatal("laundered claim", err)
			}
			h, err = tx.Claim(ClaimQuery{Post: source})
			if err != nil || len(h.Objections) != 1 || !h.Limited || h.Objections[0].CanReview != (v == p) || h.Objections[0].CanWithdraw != (v == reviewer) {
				t.Fatal(v, h, err)
			}
			for _, outcome := range []string{"withdrawn", "addressed", "corrected", "inconclusive"} {
				if v == reviewer && outcome == "withdrawn" || v == p && outcome != "withdrawn" {
					continue
				}
				if _, err = tx.AnswerChallenge(challenge, Disposition{Claim: source, Outcome: outcome, Reason: "invalid"}); !errors.Is(err, ErrDenied) {
					t.Fatal("reviewer rights", v, err)
				}
			}
			return nil
		})
	}
	var wg sync.WaitGroup
	success := make(chan string, 8)
	for range 8 {
		wg.Go(func() {
			err := s.Write(t.Context(), p, func(tx *Tx) error {
				r, err := tx.AnswerChallenge(challenge, Disposition{Claim: source, Outcome: "addressed", Reason: "resolution marker"})
				if err == nil {
					success <- r.ID
				}
				return err
			})
			if err != nil && !errors.Is(err, ErrConflict) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if len(success) != 1 {
		t.Fatal("duplicate dispositions", len(success))
	}
	answer := <-success
	mustWrite(t, s, p, func(tx *Tx) error {
		h, err := tx.Claim(ClaimQuery{Post: source})
		if err != nil || h.Post.Challenges != "answered" || h.Limited || len(h.Objections) != 1 || h.Objections[0].Response.ID != answer || h.Objections[0].Response.AllowAgents || h.Objections[0].CanReview {
			t.Fatal("wrong response", h, err)
		}
		a, err := tx.Claim(ClaimQuery{Post: child})
		if err != nil || a.Limited || tx.releaseTrail(a.Post) != nil {
			t.Fatal("independent decision", a, err)
		}
		_, err = tx.Hold(answer, "Check response")
		return err
	})
	mustWrite(t, s, member, func(tx *Tx) error {
		h, err := tx.Claim(ClaimQuery{Post: source, OpenOnly: true})
		b, _ := json.Marshal(h)
		if err != nil || h.Post.Challenges != "open" || !h.Limited || len(h.Objections) != 1 || !h.Objections[0].Withheld || h.Objections[0].CanReview || strings.Contains(string(b), "resolution marker") {
			t.Fatal("withheld answer leaked", h, err)
		}
		return nil
	})
	mustWrite(t, s, p, func(tx *Tx) error {
		_, err := tx.Hold(challenge, "Check challenge")
		return err
	})
	mustWrite(t, s, member, func(tx *Tx) error {
		h, err := tx.Claim(ClaimQuery{Post: source})
		b, _ := json.Marshal(h)
		if err != nil || !h.Limited || len(h.Objections) != 1 || !h.Objections[0].Challenge.Held || strings.Contains(string(b), "Challenge marker") {
			t.Fatal("held challenge leaked", h, err)
		}
		if _, err = tx.Claim(ClaimQuery{Post: challenge}); !errors.Is(err, ErrMissing) {
			t.Fatal(err)
		}
		return nil
	})
}

func TestChallengePrivateRelease(t *testing.T) {
	f := seedRelease(t, "openai")
	s, r := f.store, f.release
	var challenge, grant string
	mustWrite(t, s, f.admin, func(tx *Tx) error {
		challenge = citePost(t, tx, r.Thread, "challenge", "challenge-private", r.Source)
		rev, err := tx.GrantReview(r.Thread, f.reviewer.User, "CASE-2")
		grant = rev.ID
		return err
	})
	if err := f.respond(t, f.admin, true); !errors.Is(err, ErrInvalid) {
		t.Fatal("proposal signed after challenge", err)
	}
	for _, v := range []Principal{f.reviewer, f.visitor, seed(t, s)} {
		mustWrite(t, s, v, func(tx *Tx) error {
			if _, err := tx.Claim(ClaimQuery{Post: r.Source}); !errors.Is(err, ErrMissing) {
				t.Fatal(v, err)
			}
			h, err := tx.Claim(ClaimQuery{Post: r.Source, Purpose: "Review challenged post"})
			if v != f.reviewer {
				if !errors.Is(err, ErrMissing) {
					t.Fatal("access through guessed review", v, h, err)
				}
				return nil
			}
			if err != nil || len(h.Objections) != 1 || h.Objections[0].CanReview || h.Objections[0].CanWithdraw {
				t.Fatal(v, h, err)
			}
			if _, err = tx.AnswerChallenge(challenge, Disposition{Claim: r.Source, Reason: "test", Outcome: "addressed"}); !errors.Is(err, ErrMissing) {
				t.Fatal("case reviewer can answer", err)
			}
			return nil
		})
	}
	mustWrite(t, s, f.admin, func(tx *Tx) error {
		if _, err := tx.RevokeReview(grant, "Done"); err != nil {
			return err
		}
		_, err := tx.AnswerChallenge(challenge, Disposition{Claim: r.Source, Reason: "withdrawing-private", Outcome: "withdrawn"})
		return err
	})
	mustWrite(t, s, f.reviewer, func(tx *Tx) error {
		if _, err := tx.Claim(ClaimQuery{Post: r.Source, Purpose: "Review challenged post"}); !errors.Is(err, ErrMissing) {
			t.Fatal("grant survived", err)
		}
		return nil
	})
	if err := f.respond(t, f.admin, true); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, s, f.visitor, func(tx *Tx) error {
		var private Release
		if !tx.get("releases", r.ID, &private) {
			return ErrMissing
		}
		h, err := tx.Claim(ClaimQuery{Post: private.Output})
		if err != nil || len(h.Origins) != 1 || h.Origins[0].ID != private.Output || len(h.Citations) != 0 || h.Limited || !h.Complete {
			t.Fatal("release leaked ancestry", h, err)
		}
		b, _ := json.Marshal(h)
		for _, bad := range []string{r.Thread, r.Source, challenge, "challenge-private", "withdrawing-private", "private-canary"} {
			if strings.Contains(string(b), bad) {
				t.Fatal("private release leak", bad)
			}
		}
		return nil
	})
}

func TestChallengePageAndScope(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	member := Principal{p.Scope, "sam"}
	var post, th, other string
	mustWrite(t, s, member, func(tx *Tx) error {
		topic, err := tx.CreateThread(NewThread{Title: "many replies"})
		if err != nil {
			return err
		}
		th = topic.ID
		post = citePost(t, tx, th, "finding", "Primary")
		other = citePost(t, tx, th, "finding", "Separate")
		for i := range 26 {
			citePost(t, tx, th, "challenge", fmt.Sprintf("Review %d", i), post)
		}
		return nil
	})
	mustWrite(t, s, p, func(tx *Tx) error {
		seen := map[string]bool{}
		q := ClaimQuery{Post: post}
		for page, n := range []int{12, 12, 2} {
			h, err := tx.Claim(q)
			if err != nil || len(h.Objections) != n || (h.Before == "") != (page == 2) {
				t.Fatal(page, h, err)
			}
			for _, item := range h.Objections {
				id := item.Challenge.ID
				if seen[id] {
					t.Fatal("unstable cursor")
				}
				seen[id] = true
				outcome := "addressed"
				if page == 2 {
					outcome = "corrected"
				}
				if _, err = tx.AnswerChallenge(id, Disposition{Claim: post, Outcome: outcome, Reason: "Cited counts"}); err != nil {
					return err
				}
			}
			if page == 0 {
				if _, err = tx.Claim(ClaimQuery{Post: other, Before: h.Before}); !errors.Is(err, ErrMissing) {
					t.Fatal("cross-post marker", err)
				}
			}
			q.Before = h.Before
		}
		h, err := tx.Claim(ClaimQuery{Post: post, OpenOnly: true})
		if err != nil || !h.Limited || h.Post.Challenges != "limited" || len(h.Objections) != 0 {
			t.Fatal("correction lost", err, h)
		}
		return nil
	})
}

func TestCitationWalkBounds(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	mustWrite(t, s, p, func(tx *Tx) error {
		th, err := tx.CreateThread(NewThread{Title: "Chain"})
		if err != nil {
			return err
		}
		id := citePost(t, tx, th.ID, "finding", "source")
		for range maxClaimDepth + 1 {
			id = citePost(t, tx, th.ID, "finding", "quote", id)
		}
		h, err := tx.Claim(ClaimQuery{Post: id})
		if err != nil || h.Complete || !h.Limited || len(h.Origins) != 0 || len(h.Citations) != maxClaimDepth || tx.releaseTrail(h.Post) == nil {
			t.Fatal("truncation treated as complete", h, err)
		}
		var mid []string
		for i := range 8 {
			var leaves []string
			for j := range 10 {
				p := Post{ID: ID("post"), Thread: th.ID, Author: "sam", Intent: "result", Created: time.Now(), Text: fmt.Sprint(i, j)}
				tx.save("posts", p.ID, p)
				leaves = append(leaves, p.ID)
			}
			mid = append(mid, citePost(t, tx, th.ID, "result", "cited", leaves...))
		}
		id = citePost(t, tx, th.ID, "result", "wide", mid...)
		h, err = tx.Claim(ClaimQuery{Post: id})
		if err != nil || h.Complete || !h.Limited || len(h.Citations) != maxClaimPosts-1 {
			t.Fatal("unbounded walk", len(h.Citations), err)
		}
		return nil
	})
}

func TestModelChallengeRequiresActualTeamExcerpt(t *testing.T) { exerciseChallenge(t, "open") }

func TestLimitedChallenge(t *testing.T) {
	for _, s := range []string{"full", "reported", "no-target", "paused", "mentions"} {
		t.Run(s, func(t *testing.T) { exerciseChallenge(t, s) })
	}
}
func exerciseChallenge(t *testing.T, scenario string) {
	t.Helper()
	db := database(t)
	s, p, d, price := limitFixture(t, db)
	var shown, absent, external string
	const msg = "Measured on a limited sample"
	mustWrite(t, s, p, func(tx *Tx) error {
		th, err := tx.CreateThread(NewThread{Title: "Another discussion"})
		if err != nil {
			return err
		}
		add := func(id string) string {
			r, err := tx.Post(id, NewPost{Intent: "finding", Text: msg, AllowAgents: true})
			if err != nil {
				t.Fatal(err)
			}
			return r.ID
		}
		external = add(th.ID)
		r, err := tx.Create(NewMission{Mode: Connected, Binding: d.Binding, Goal: "Compare source records", Budget: 500, Forum: true, Providers: []string{"openai", "anthropic"}})
		if err != nil {
			return err
		}
		m, err := tx.Mission(r.ID)
		if err != nil {
			return err
		}
		shown = add(m.Topic)
		absent = add(m.Topic)
		return nil
	})
	j, err := s.Claim(t.Context(), p.Scope, price)
	if err != nil || len(j.Posts) != 3 {
		t.Fatal("missing forum inputs", len(j.Posts), err)
	}
	j.Request = &ModelRequest{Bytes: 431, Digest: Digest([]byte(j.Task.Attempt)), Forum: []PostRange{{ID: shown, Bytes: 8, Total: len(msg)}, {ID: external, Bytes: len(msg), Total: len(msg)}}}
	if _, err = s.CheckIn(t.Context(), []Job{j}); err != nil {
		t.Fatal(err)
	}
	a := Action{Kind: "post", Intent: "challenge", Text: "What was the observation period?", Post: shown}
	mustWrite(t, s, p, func(tx *Tx) error {
		for _, id := range []string{absent, external, ID("post")} {
			q := a
			q.Post = id
			if _, err := tx.agentCitation(j.Mission, j.Task, q); !errors.Is(err, ErrDenied) {
				t.Fatal("invalid citation to", id, err)
			}
			if err := tx.inputReport(j.Mission, j.Task, id, "accuracy", true); !errors.Is(err, ErrDenied) {
				t.Fatal("automatic report about an unseen or unrelated post", id, err)
			}
		}
		if scenario == "paused" {
			var th Thread
			if !tx.get("threads", j.Mission.Topic, &th) {
				t.Fatal("missing topic")
			}
			th.AgentsPaused = true
			tx.save("threads", th.ID, th)
			if err := tx.inputReport(j.Mission, j.Task, shown, "accuracy", true); !errors.Is(err, ErrDenied) {
				t.Fatal("automatic report during pause", err)
			}
		}
		if scenario == "mentions" {
			a.Text = strings.Repeat("@", 13) + " When was this measured?"
		}
		if scenario == "reported" {
			if _, err := tx.Report(shown, "accuracy"); err != nil {
				return err
			}
		}
		if scenario == "no-target" {
			a.Post = ""
		}
		if scenario == "full" || scenario == "reported" || scenario == "no-target" {
			for range 60 {
				key := ID("post")
				tx.save("posts", key, Post{ID: key, Author: ID("agent"), Thread: j.Mission.Topic, Mission: j.Mission.ID, Intent: "finding", Text: "Another observation", Created: tx.Now})
			}
			if tx.allowPost(false, j.Task.ID, j.Mission.ID, a.Text) {
				t.Fatal("expected saturated topic")
			}
		}
		return nil
	})
	if err = s.Complete(t.Context(), j, Outcome{Action: a, Input: 12, Output: 4, Reference: ID("reply"), Charge: 4}); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		h, err := tx.Claim(ClaimQuery{Post: shown})
		if err != nil {
			return err
		}
		items := tx.Incidents()
		if scenario != "open" {
			if len(h.Objections) != 0 || h.Limited || h.Post.Held {
				t.Fatal("a report cannot create or adjudicate an objection", h)
			}
			if scenario != "full" && scenario != "reported" {
				if len(items) != 0 {
					t.Fatal("unexpected report", items)
				}
				return nil
			}
			if len(items) != 1 || items[0].Source != shown || items[0].Category != "accuracy" || items[0].Affected != 0 || items[0].State != "open" {
				t.Fatal(items)
			}
			one := items[0]
			if scenario == "reported" {
				if one.Actor != p.User || one.Unposted {
					t.Fatal("existing report changed", one)
				}
				return nil
			}
			if !one.Unposted || one.Actor != j.Task.Attempt || !strings.Contains(one.Reason, "posting limit") {
				t.Fatal(one)
			}
			if src, err := tx.InspectIncident(one.ID); err != nil || src.Text != msg {
				t.Fatal(src, err)
			}
			b, err := json.Marshal(items)
			if err != nil || strings.Contains(string(b), msg) || strings.Contains(string(b), a.Text) {
				t.Fatal("transferred free text")
			}
			if _, err := tx.Resolve(one.ID, "Reviewed the measurement window."); err != nil {
				return err
			}
			done, err := tx.Cases("closed", "")
			if err != nil || len(done.Items) != 1 || !done.Items[0].Unposted {
				t.Fatal(done, err)
			}
			return nil
		}
		if len(items) != 0 {
			t.Fatal("successful post raised an incident", items)
		}
		if err != nil || len(h.Objections) != 1 || !h.Limited || h.Objections[0].Challenge.Attempt != j.Task.Attempt {
			t.Fatal("lost agent attribution", h, err)
		}
		return nil
	})
}
