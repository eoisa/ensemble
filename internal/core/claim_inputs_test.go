package core

import (
	"slices"
	"testing"
)

func TestDisputedForumAssignment(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	author, critic := Principal{p.Scope, "sam"}, Principal{p.Scope, "zoe"}
	topic := testTopic(t, s, p, false)
	source := testPosts(t, s, author, topic, 1, true, "")[0]
	var derived, unrelated, challenge string
	mustWrite(t, s, author, func(tx *Tx) error {
		r, err := tx.Post(topic, NewPost{Intent: "finding", Text: "Schedule an experiment for returning users", AllowAgents: true, References: []string{source}})
		derived = r.ID
		return err
	})
	independent := testTopic(t, s, p, false)
	unrelated = testPosts(t, s, p, independent, 1, true, "")[0]
	mustWrite(t, s, p, func(tx *Tx) error {
		_, err := tx.Create(NewMission{Mode: Connected, Binding: "bound", Providers: []string{"openai"}, Goal: "Follow two topics", Forum: true, Follow: []string{topic, independent}})
		return err
	})
	claim := func() Job {
		j, err := s.Claim(t.Context(), p.Scope, func(Scope, Mission, Task) (Quote, error) { return Quote{MaxCost: 1, Provider: "openai/test"}, nil })
		if err != nil {
			t.Fatal(err)
		}
		return j
	}
	before := claim()
	if len(before.Posts) != 3 {
		t.Fatal("missing initial selection", len(before.Posts))
	}
	mustWrite(t, s, critic, func(tx *Tx) error {
		challenge = citePost(t, tx, topic, "challenge", "Question the cohort size", source)
		return nil
	})
	// The challenge does not invalidate already issued work.
	if err := s.Renew(t.Context(), before); err != nil {
		t.Fatal(err)
	}
	complete(t, s, before, Action{Kind: "note", Text: "Recheck cohort membership"}, 1)
	during := claim()
	if len(during.Posts) != 1 || during.Posts[0].ID != unrelated {
		t.Fatalf("expected only the unrelated post while disputed, got %d", len(during.Posts))
	}
	if !slices.Equal(before.Mission.Context, during.Mission.Context) {
		t.Fatal("rewrote exposure history")
	}
	if err := s.View(t.Context(), p, func(tx *Tx) error {
		old, err := tx.Inputs(before.Task.Attempt)
		if err != nil {
			return err
		}
		current, err := tx.Inputs(during.Task.Attempt)
		if err != nil {
			return err
		}
		if old.ForumOmitted != 0 || current.ForumOmitted != 2 || !slices.Contains(old.Direct, source) || !slices.Contains(old.Direct, derived) || !slices.Equal(current.Direct, []string{unrelated}) || !slices.Equal(old.Sources, current.Sources) {
			t.Fatal("inconsistent receipt")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		_, err := tx.AnswerChallenge(challenge, Disposition{Claim: source, Outcome: "addressed", Reason: "All cohorts were included"})
		return err
	})
	complete(t, s, during, Action{Kind: "note", Text: "Review new evidence"}, 1)
	after := claim()
	if len(after.Posts) != 3 {
		t.Fatal("addressed claim was never reconsidered")
	}
}

func TestDisputedForumDecisions(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	author, critic := Principal{p.Scope, "sam"}, Principal{p.Scope, "zoe"}
	for _, decision := range []string{"addressed", "withdrawn", "corrected", "inconclusive"} {
		t.Run(decision, func(t *testing.T) {
			topic := testTopic(t, s, p, false)
			source := testPosts(t, s, author, topic, 1, true, "")[0]
			var challenge, answer string
			mustWrite(t, s, critic, func(tx *Tx) error {
				challenge = citePost(t, tx, topic, "challenge", "Question the cohort size", source)
				return nil
			})
			fresh := func(want bool) {
				t.Helper()
				mustWrite(t, s, p, func(tx *Tx) error {
					m := Mission{Forum: true, Follow: []string{topic}}
					posts, omitted, _ := tx.expose(&m, Task{Grant: Grant{Forum: true}})
					if want {
						if len(posts) != 1 || posts[0].ID != source || omitted != 0 || !slices.Equal(m.Context, []string{source}) {
							t.Fatal("missing eligible source", len(posts), omitted)
						}
					} else if len(posts) != 0 || omitted != 1 || len(m.Context) > 0 || len(m.FullTopics) > 0 {
						t.Fatal("disputed source recorded in new mission", len(posts), omitted, m.Context)
					}
					return nil
				})
			}
			fresh(false)
			decider := p
			if decision == "withdrawn" {
				decider = critic
			}
			mustWrite(t, s, decider, func(tx *Tx) error {
				r, err := tx.AnswerChallenge(challenge, Disposition{Claim: source, Outcome: decision, Reason: "Checked the source cohort"})
				answer = r.ID
				return err
			})
			fresh(decision == "addressed" || decision == "withdrawn")
			mustWrite(t, s, p, func(tx *Tx) error { _, err := tx.Hold(answer, "Review the response"); return err })
			fresh(false)
		})
	}
}

func TestDisputedForumPerRootBounds(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	topic, other := testTopic(t, s, p, false), testTopic(t, s, p, false)
	mustWrite(t, s, p, func(tx *Tx) error {
		mk := func(thread string, refs ...string) Post {
			a := Post{ID: ID("post"), Thread: thread, Author: "sam", Text: "Same wording", Intent: "finding", AllowAgents: true, ScreenVersion: boardScreenVersion, Created: tx.Now, References: refs}
			tx.save("posts", a.ID, a)
			return a
		}
		root := mk(topic)
		leaf := root
		for range maxClaimDepth {
			leaf = mk(topic, leaf.ID)
		}
		long := mk(topic, leaf.ID)
		across := mk(other, root.ID)
		absent := mk(topic)
		// Exercise a missing level without introducing a broken foreign key.
		absent.References = []string{ID("post")}
		safe := mk(topic, root.ID)
		safe.References = append(safe.References, root.ID)
		got := tx.claimTrails([]Post{long, leaf, across, absent, safe, root})
		if len(got) != 6 || !got[0].history.Limited || got[0].history.Complete || got[1].history.Limited || len(got[1].history.Citations) != maxClaimDepth ||
			!got[2].missing || !got[3].missing || got[4].history.Limited || len(got[4].history.Origins) != 1 || got[5].history.Limited {
			for i, w := range got {
				t.Log(i, w.missing, w.history.Complete, w.history.Limited, len(w.history.Citations), len(w.history.Origins))
			}
			t.Fatal("one source changed another source's review", tx.failure)
		}
		if _, err := tx.claimTrail(absent); err != ErrMissing {
			t.Fatal("empty level accepted", err)
		}
		m := Mission{Forum: true, TeamOnly: true, Context: []string{long.ID, leaf.ID, across.ID, safe.ID}}
		selected, skipped, _ := tx.expose(&m, Task{Grant: Grant{Forum: true}})
		if skipped != 2 || len(selected) != 2 || len(m.Context) != 4 {
			t.Fatal("review crossed bounds", skipped, len(selected), m.Context)
		}
		return nil
	})
}
