package core

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func changeAgents(t *testing.T, s *Store, p Principal, id string, r int, action string) error {
	t.Helper()
	return s.Write(t.Context(), p, func(tx *Tx) error {
		result, err := tx.SetParticipation(id, AgentParticipation{Revision: r, Action: action, Reason: "private moderation reason"})
		if err == nil && (result.ID != id || result.State != action+"d") {
			t.Fatal("wrong confirmation", result)
		}
		return err
	})
}
func TestDiscussionAgentPolicy(t *testing.T) {
	a, b := database(t), database(t)
	p := seed(t, a)
	q := seed(t, b)
	one, two, priv := testTopic(t, a, p, false), testTopic(t, a, p, false), testTopic(t, a, p, true)
	source, other := testPosts(t, a, p, one, 1, true, "")[0], testPosts(t, a, p, two, 1, true, "")[0]
	for _, user := range []string{"sam", "zoe", "bot"} {
		if err := changeAgents(t, b, Principal{p.Scope, user}, one, 1, "pause"); !errors.Is(err, ErrDenied) {
			t.Fatal(user, err)
		}
	}
	for _, tc := range []struct {
		p  Principal
		id string
	}{{p, priv}, {q, one}, {p, ID("thread")}} {
		if err := changeAgents(t, b, tc.p, tc.id, 1, "pause"); !errors.Is(err, ErrMissing) {
			t.Fatal(err)
		}
	}
	if err := changeAgents(t, b, p, one, 1, "toggle"); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	mustWrite(t, a, p, func(tx *Tx) error {
		_, err := tx.Create(NewMission{Mode: Connected, Binding: "bound", Providers: []string{"openai"}, Goal: "Read onboarding observations", Forum: true, Follow: []string{one, two}})
		return err
	})
	claim := func() Job {
		j, err := a.Claim(t.Context(), p.Scope, func(Scope, Mission, Task) (Quote, error) { return Quote{MaxCost: 1, Provider: "openai/test"}, nil })
		if err != nil {
			t.Fatal(err)
		}
		return j
	}
	first := claim()
	if len(first.Posts) != 2 {
		t.Fatal("initial selection")
	}
	if err := changeAgents(t, b, p, one, 1, "pause"); err != nil {
		t.Fatal(err)
	}
	if err := a.Renew(t.Context(), first); err != nil {
		t.Fatal("altered earlier grant", err)
	}
	for _, tc := range []struct {
		r      int
		action string
	}{{1, "resume"}, {2, "pause"}} {
		if err := changeAgents(t, a, p, one, tc.r, tc.action); !errors.Is(err, ErrConflict) {
			t.Fatal("stale or duplicate", err)
		}
	}
	post := func(user string, allow bool) error {
		return a.Write(t.Context(), Principal{p.Scope, user}, func(tx *Tx) error {
			_, err := tx.Post(one, NewPost{Text: "Four people tried this step.", Intent: "finding", AllowAgents: allow})
			return err
		})
	}
	if err := post("sam", true); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if err := post("bot", false); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if err := post("sam", false); err != nil {
		t.Fatal(err)
	}
	complete(t, a, first, Action{Kind: "note", Text: "Measure another step."}, 1)
	during := claim()
	if len(during.Posts) != 1 || during.Posts[0].ID != other || !slices.Equal(first.Mission.Context, during.Mission.Context) {
		t.Fatal("altered source lineage or delivered paused content")
	}
	if err := a.View(t.Context(), p, func(tx *Tx) error {
		e, err := tx.Inputs(during.Task.Attempt)
		if err != nil {
			return err
		}
		if e.ForumPaused != 1 || e.ForumOmitted != 0 || !slices.Equal(e.Direct, []string{other}) || !slices.Contains(e.Sources, source) {
			t.Fatal("incorrect omission receipt")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// An already leased post cannot race past a pause of the team's topic.
	if err := changeAgents(t, b, p, during.Mission.Topic, 1, "pause"); err != nil {
		t.Fatal(err)
	}
	complete(t, a, during, Action{Kind: "post", Intent: "finding", Text: "A blocked contribution."}, 1)
	if err := changeAgents(t, b, p, one, 2, "resume"); err != nil {
		t.Fatal(err)
	}
	next := claim()
	if len(next.Posts) != 2 || !slices.ContainsFunc(next.Posts, func(v Post) bool { return v.ID == source }) {
		t.Fatal("missing eligible posts after resume")
	}
	if err := a.View(t.Context(), Principal{p.Scope, "sam"}, func(tx *Tx) error {
		var count int
		tx.read("SELECT count(*) FROM ensemble.posts WHERE topic_id=$1", &count, during.Mission.Topic)
		if count != 0 {
			t.Fatal("new agent post entered paused team thread")
		}
		events := tx.Events("", 0, 300)
		seen := map[string]bool{}
		for _, e := range events {
			if strings.Contains(e.Detail, "private moderation") || e.Private {
				t.Fatal("private moderation note disclosed")
			}
			seen[e.Kind] = true
		}
		for _, kind := range []string{"forum.agents_paused", "forum.agents_resumed", "forum.post_skipped"} {
			if !seen[kind] {
				t.Fatal("missing public receipt", kind)
			}
		}
		return tx.failure
	}); err != nil {
		t.Fatal(err)
	}
}

func TestDiscussionPausedBeforeFirstSelection(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := testTopic(t, s, p, false)
	testPosts(t, s, p, id, 3, true, "")
	if err := changeAgents(t, s, p, id, 1, "pause"); err != nil {
		t.Fatal(err)
	}
	var live, once Mission
	mustWrite(t, s, p, func(tx *Tx) error {
		live = Mission{Mode: Local, Forum: true, Follow: []string{id}, Created: tx.Now}
		once = Mission{Mode: Local, Forum: true, Created: tx.Now}
		for _, m := range []*Mission{&live, &once} {
			posts, omitted, paused := tx.expose(m, Task{Grant: Grant{Forum: true}})
			if len(posts) != 0 || len(m.Context) != 0 || omitted != 0 || paused < 1 {
				t.Fatal("new exposure from a paused discussion", len(posts), len(m.Context), omitted, paused)
			}
		}
		return tx.failure
	})
	if err := changeAgents(t, s, p, id, 2, "resume"); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		for _, m := range []*Mission{&live, &once} {
			posts, _, paused := tx.expose(m, Task{Grant: Grant{Forum: true}})
			if (len(posts) > 0) != (m == &live) || paused != 0 {
				t.Fatal("one-time feed was silently subscribed", len(posts), paused)
			}
		}
		return tx.failure
	})
}

func TestDiscussionPausesIndependentChecks(t *testing.T) {
	for _, stage := range []string{"create", "assign", "decide", "run"} {
		t.Run(stage, func(t *testing.T) {
			s := database(t)
			p := seed(t, s)
			post := postCheck(t, s, p)
			spec := toolSpec()
			in := NewMission{LocalModel: DeviceModel, Binding: "offline", Tools: []ToolSpec{spec}, ToolIDs: []string{spec.Digest()}, Forum: true, Deliverable: "report", RepeatPost: post.ID}
			pause := func() {
				if err := changeAgents(t, s, p, post.Thread, 1, "pause"); err != nil {
					t.Fatal(err)
				}
			}
			if stage == "create" {
				pause()
			}
			var mid string
			err := s.Write(t.Context(), p, func(tx *Tx) error {
				r, err := tx.Create(in)
				mid = r.ID
				return err
			})
			if stage == "create" {
				if !errors.Is(err, ErrMissing) {
					t.Fatal("paused check accepted", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if stage == "assign" {
				pause()
			} else {
				j := checkDispatch(t, s, toolNext(t, s, p), nil)
				if stage == "decide" {
					pause()
				}
				complete(t, s, j, Action{Kind: "repeat_check", Post: post.ID}, 0)
				if stage == "run" {
					pause()
				}
			}
			if _, err := s.Claim(t.Context(), p.Scope, toolPricing); !errors.Is(err, ErrIdle) {
				t.Fatal("unexpected work", err)
			}
			m := inspect(t, s, p, mid).Mission
			if m.State != "blocked" || m.Tools[0].Attempts != 0 {
				t.Fatal("unapproved tool run", stage, m.State)
			}
			if err := changeAgents(t, s, p, post.Thread, 2, "resume"); err != nil {
				t.Fatal(err)
			}
			if _, err := s.Claim(t.Context(), p.Scope, toolPricing); !errors.Is(err, ErrIdle) {
				t.Fatal("resumed without mission authority", err)
			}
		})
	}
}
