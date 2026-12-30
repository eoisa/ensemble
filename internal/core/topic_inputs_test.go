package core

import (
	"errors"
	"fmt"
	"slices"
	"testing"
)

func testTopic(t *testing.T, s *Store, p Principal, private bool) string {
	t.Helper()
	var id string
	mustWrite(t, s, p, func(tx *Tx) error {
		r, err := tx.CreateThread(NewThread{Title: "Source topic", Private: private})
		id = r.ID
		return err
	})
	return id
}

func testPosts(t *testing.T, s *Store, p Principal, topic string, count int, agent bool, route string) []string {
	t.Helper()
	ids := []string{}
	mustWrite(t, s, p, func(tx *Tx) error {
		for i := range count {
			r, err := tx.Post(topic, NewPost{Intent: "finding", Text: fmt.Sprintf("Observation %d", i), AllowAgents: agent, Route: route})
			if err != nil {
				return err
			}
			ids = append(ids, r.ID)
		}
		return nil
	})
	return ids
}
func TestTopicAccess(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	q := seed(t, s)
	open := testTopic(t, s, p, false)
	post := testPosts(t, s, p, open, 1, true, "")[0]
	mustWrite(t, s, p, func(tx *Tx) error {
		if tx.eligible([]string{post, post}, delivery{Workspace: true}) || tx.eligible([]string{post, "missing"}, delivery{Workspace: true}) {
			t.Fatal("ambiguous sources accepted")
		}
		return tx.failure
	})
	secret := testTopic(t, s, p, true)
	foreign := testTopic(t, s, q, false)
	topic := testTopic(t, s, p, false)
	for _, principal := range []Principal{p, {p.Scope, "sam"}, {p.Scope, "zoe"}} {
		for _, id := range []string{secret, foreign, "absent"} {
			err := s.Write(t.Context(), principal, func(tx *Tx) error {
				_, err := tx.Create(NewMission{Goal: "Compare.", Forum: true, Follow: []string{topic, id}})
				return err
			})
			if !errors.Is(err, ErrMissing) {
				t.Fatal("thread existence leaked", err)
			}
		}
	}
	for _, m := range []NewMission{
		{TeamOnly: true}, {Follow: []string{topic}}, {Forum: true, TeamOnly: true, Follow: []string{topic}},
		{Forum: true, Follow: []string{"invalid id"}}, {Forum: true, Follow: []string{topic, topic}},
		{Forum: true, Follow: []string{"a", "b", "c", "d", "e"}},
	} {
		m.Goal = "Compare."
		err := s.Write(t.Context(), p, func(tx *Tx) error { _, err := tx.Create(m); return err })
		if !errors.Is(err, ErrInvalid) {
			t.Fatal(m, err)
		}
	}
}

func TestFollowSelectedTopics(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	a, b, other := testTopic(t, s, p, false), testTopic(t, s, p, false), testTopic(t, s, p, false)
	first := testPosts(t, s, p, a, 5, true, "")
	second := testPosts(t, s, p, b, 1, true, "openai")[0]
	testPosts(t, s, p, a, 2, true, "anthropic")
	testPosts(t, s, p, b, 1, false, "")
	testPosts(t, s, p, other, 7, true, "")
	var id string
	mustWrite(t, s, p, func(tx *Tx) error {
		r, err := tx.Create(NewMission{Mode: Connected, Binding: "bound", Providers: []string{"openai"}, Goal: "Follow only A and B.", Forum: true, Follow: []string{a, b}})
		id = r.ID
		return err
	})
	claim := func() Job {
		j, err := s.Claim(t.Context(), p.Scope, func(Scope, Mission, Task) (Quote, error) { return Quote{MaxCost: 1, Provider: "openai/test"}, nil })
		if err != nil {
			t.Fatal(err)
		}
		return j
	}
	j := claim()
	if err := s.Renew(t.Context(), j); err != nil {
		t.Fatal("valid selection rejected", err)
	}
	if j.Mission.ID != id || len(j.Posts) != 3 || j.Posts[0].ID != first[3] || j.Posts[1].ID != second || j.Posts[2].ID != first[4] {
		t.Fatal(j.Posts)
	}
	tampered := j
	tampered.Mission.Follow = []string{other}
	if err := s.Renew(t.Context(), tampered); !errors.Is(err, ErrStale) {
		t.Fatal("worker widened scope", err)
	}
	complete(t, s, j, Action{Kind: "note", Text: "Test a second observation."}, 1)
	next := testPosts(t, s, p, a, 3, true, "")
	team := testPosts(t, s, p, j.Mission.Topic, 1, true, "")[0]
	testPosts(t, s, p, j.Mission.Topic, 1, false, "")
	k := claim()
	if len(k.Posts) != 6 || len(k.Mission.Context) != 6 || !slices.Equal(k.Mission.FullTopics, []string{a}) || k.Posts[5].ID != team || k.Posts[4].ID != next[2] || k.Posts[3].ID != second || slices.Contains(k.Mission.Context, next[0]) {
		t.Fatal("wrong selection", k.Posts, k.Mission.FullTopics)
	}
	if err := s.View(t.Context(), p, func(tx *Tx) error {
		e, err := tx.Inputs(k.Task.Attempt)
		if err != nil {
			return err
		}
		if len(e.ForumInputs) != len(k.Posts) || len(e.Direct) != 6 {
			return errors.New("incomplete scope audit")
		}
		for i, item := range e.ForumInputs {
			if item.ID != e.Direct[i] || item.Thread != k.Posts[i].Thread || (i < 5 && item.Reason != "followed") || (i == 5 && item.Reason != "team") {
				return errors.New("different reason or post")
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	complete(t, s, k, Action{Kind: "note", Text: "Inspect new material."}, 1)
	overflow := testPosts(t, s, p, a, 1, true, "")[0]
	fresh := testPosts(t, s, p, b, 1, true, "")[0]
	last := claim()
	if slices.Contains(last.Mission.Context, overflow) || !slices.Contains(last.Mission.Context, fresh) || len(last.Mission.Context) != 7 {
		t.Fatal("topic budget not independent", last.Mission.Context)
	}
	mustWrite(t, s, p, func(tx *Tx) error { _, err := tx.Hold(first[3], "Retract an older finding"); return err })
	if err := s.Renew(t.Context(), last); !errors.Is(err, ErrStale) {
		t.Fatal("early source could not revoke an active attempt", err)
	}
	if m := inspect(t, s, p, id).Mission; m.State != "paused" || m.Withheld != 1 {
		t.Fatal("withdrawal missed a subscription", m)
	}
}

func TestTeamOnlyAndEmptySeed(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	a := testTopic(t, s, p, false)
	testPosts(t, s, p, a, 1, true, "")
	mustWrite(t, s, p, func(tx *Tx) error {
		_, err := tx.Create(NewMission{Goal: "Only use our discussion", Forum: true, TeamOnly: true})
		return err
	})
	j := take(t, s, p, 1)
	if len(j.Posts) != 0 || len(j.Mission.Context) != 0 {
		t.Fatal("outside workspace post reached the team")
	}
	complete(t, s, j, Action{Kind: "note", Text: "Look for new results."}, 1)
	team := testPosts(t, s, p, j.Mission.Topic, 1, true, "")[0]
	k := take(t, s, p, 1)
	if len(k.Posts) != 1 || k.Posts[0].ID != team {
		t.Fatal("team cannot discuss its findings", k.Posts)
	}
	// No public sources the first time, then a late promotion of an older post.
	q := seed(t, s)
	old := testTopic(t, s, q, false)
	id := testPosts(t, s, q, old, 1, false, "")[0]
	makeMission(t, s, q, 100, true)
	job := take(t, s, q, 1)
	if !job.Mission.ForumSeeded || len(job.Posts) != 0 {
		t.Fatal(job.Posts)
	}
	complete(t, s, job, Action{Kind: "note", Text: "Investigate next."}, 1)
	mustWrite(t, s, q, func(tx *Tx) error {
		var item Post
		if !tx.get("posts", id, &item) {
			return ErrMissing
		}
		item.AllowAgents = true
		tx.save("posts", id, item)
		return nil
	})
	job = take(t, s, q, 1)
	if len(job.Posts) != 0 {
		t.Fatal("late addition to a closed feed")
	}
}

func TestPrioritizeTopics(t *testing.T) {
	m := Mission{Topic: "team", Follow: []string{"a", "b", "c", "d"}}
	var posts []Post
	for _, topic := range []string{"d", "a", "a", "team", "b", "b", "c", "team", "a", "c", "a", "team", "team", "team"} {
		posts = append(posts, Post{Thread: topic, ID: ID("post")})
	}
	out := prioritizeTopics(m, posts)
	if len(out) != len(posts) {
		t.Fatal(len(out))
	}
	for i, id := range []string{"team", "a", "b", "c", "d"} {
		var latest string
		for _, p := range posts {
			if p.Thread == id {
				latest = p.ID
			}
		}
		if out[len(out)-1-i].ID != latest {
			t.Fatal(id, out)
		}
	}
}
