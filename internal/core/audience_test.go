package core

import (
	"errors"
	"slices"
	"testing"
)

func TestModelAudiences(t *testing.T) {
	// Independent permission sets. Local processing is present in all of
	// them. Only unrestricted inputs can influence a publishing mission.
	masks := map[string]uint8{"": 15, "local": 1, "openai": 3, "anthropic": 5, "models": 7}
	for a, x := range masks {
		for b, y := range masks {
			for c, z := range masks {
				if got, ok := masks[intersect(intersect(a, b), c)]; !ok || got != x&y&z {
					t.Fatalf("combined %q %q %q as %d, want %d", a, b, c, got, x&y&z)
				}
			}
		}
	}
	f := seedRelease(t, "models")
	if err := f.respond(t, f.admin, true); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, f.store, f.proposer, func(tx *Tx) error {
		page, err := tx.Forum(ForumQuery{Thread: f.release.Target})
		if err != nil {
			return err
		}
		if page.Discussion == nil || len(page.Discussion.Posts) != 1 {
			return ErrMissing
		}
		source := page.Discussion.Posts[0]
		for _, test := range []struct {
			providers []string
			publish   bool
			allowed   bool
		}{
			{nil, false, false},
			{[]string{"openai"}, false, true},
			{[]string{"anthropic"}, false, true},
			{[]string{"openai", "anthropic"}, false, true},
			{[]string{"anthropic", "openai"}, false, true},
			{[]string{"openai", "openai"}, false, false},
			{[]string{"models"}, false, false},
			{[]string{"newprovider"}, false, false},
			{[]string{"anthropic", "newprovider"}, false, false},
			{[]string{"openai", "anthropic", "newprovider"}, false, false},
			{[]string{"openai"}, true, false},
			{[]string{"anthropic"}, true, false},
			{[]string{"openai", "anthropic"}, true, false},
		} {
			for _, feed := range []string{"recent", "followed", "team"} {
				m := Mission{ID: "test", Created: tx.Now, Mode: Connected, Publish: test.publish, Providers: test.providers, Forum: true}
				switch feed {
				case "followed":
					m.Follow = []string{source.Thread}
				case "team":
					m.TeamOnly = true
					m.Topic = source.Thread
				}
				got, _, _ := tx.expose(&m, Task{Grant: Grant{Forum: true}})
				if (len(got) == 1 && got[0].ID == source.ID) != test.allowed || len(got) > 1 {
					t.Fatalf("%v %s selected %v", test, feed, got)
				}
				m.Context = []string{source.ID}
				if tx.sourcesClear(m) != test.allowed {
					t.Fatalf("%v %s mismatched use-time check", test, feed)
				}
			}
		}
		for _, test := range []struct{ request, want string }{
			{"", "models"}, {"local", "local"}, {"models", "models"}, {"openai", "openai"}, {"anthropic", "anthropic"},
		} {
			r, err := tx.Post(source.Thread, NewPost{Intent: "result", AllowAgents: true, Text: "Use a separate cohort. " + test.request, References: []string{source.ID}, Route: test.request})
			if err != nil {
				return err
			}
			var p Post
			if !tx.get("posts", r.ID, &p) || p.Route != test.want {
				t.Fatal(test, p)
			}
		}
		return nil
	})
}

func TestModelMissionKeepsUncitedRestrictions(t *testing.T) {
	t.Run("all", func(t *testing.T) { checkUncitedRestrictions(t, "") })
	t.Run("snapshot", func(t *testing.T) { checkUncitedRestrictions(t, demoBoardID) })
}
func checkUncitedRestrictions(t *testing.T, pin string) {
	f := seedReleaseFor(t, "models", pin)
	if err := f.respond(t, f.admin, true); err != nil {
		t.Fatal(err)
	}
	s, p := f.store, f.admin
	var mid, summary string
	mustWrite(t, s, p, func(tx *Tx) error {
		page, err := tx.Forum(ForumQuery{Thread: f.release.Target})
		if err != nil {
			return err
		}
		summary = page.Discussion.Posts[0].ID
		r, err := tx.Create(NewMission{Mode: Connected, Binding: "approved", Goal: "Follow up on the aggregate only.", Roles: []string{"lead", "analyst"}, Providers: []string{"openai", "anthropic"}, Forum: true, Follow: []string{f.release.Target}})
		mid = r.ID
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
	if j.Mission.ID != mid || len(j.Posts) != 1 || j.Posts[0].ID != summary || j.Posts[0].AgentSnapshot != pin || j.Posts[0].AgentVersion != agentVersion(pin) {
		t.Fatal("missing summary")
	}
	complete(t, s, j, Action{Kind: "post", Intent: "finding", Text: "Run a separate test for mobile."}, 1)
	var post string
	mustWrite(t, s, p, func(tx *Tx) error {
		page, err := tx.Forum(ForumQuery{Thread: j.Mission.Topic})
		if err != nil {
			return err
		}
		if page.Discussion == nil || len(page.Discussion.Posts) != 1 {
			t.Fatal("missing worker post")
		}
		post = page.Discussion.Posts[0].ID
		var raw Post
		if !tx.get("posts", post, &raw) || raw.Route != "models" || raw.AgentSnapshot != pin || raw.AgentVersion != agentVersion(pin) || !slices.Contains(raw.Derived, summary) || len(raw.References) > 0 {
			t.Fatal("lost uncited dependency", raw)
		}
		if _, err = tx.Promote(post, "Review in another team"); err != nil {
			return err
		}
		if tx.eligible([]string{post}, delivery{Workspace: true, Snapshot: demoBoardID, Provider: "external"}) {
			t.Fatal("promotion widened inherited route")
		}
		for _, id := range []string{"", demoBoardID, "src_other"} {
			if tx.eligible([]string{post}, delivery{Workspace: true, Snapshot: id, Provider: "anthropic"}) != (pin == "" || pin == id) {
				t.Fatal("wrong promotion scope", id)
			}
		}
		return nil
	})
	next := claim()
	mustWrite(t, s, p, func(tx *Tx) error {
		if _, err := tx.Hold(f.release.Source, "Removed from pilot."); err != nil {
			return err
		}
		var held Post
		if !tx.get("posts", post, &held) || !held.Held || tx.sourcesClear(next.Mission) {
			t.Fatal("withdrawal missed the derived post or context")
		}
		return nil
	})
	if err := s.Renew(t.Context(), next); !errors.Is(err, ErrStale) {
		t.Fatal("withdrawn source renewed", err)
	}
}
