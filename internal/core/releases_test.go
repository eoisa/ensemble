package core

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type releaseCase struct {
	store                              *Store
	proposer, admin, reviewer, visitor Principal
	release                            Release
}

func seedRelease(t *testing.T, audience string) releaseCase {
	t.Helper()
	return seedReleaseFor(t, audience, "")
}
func seedReleaseFor(t *testing.T, audience, snapshot string) releaseCase {
	t.Helper()
	s := database(t)
	p := seed(t, s)
	f := releaseCase{store: s, proposer: Principal{p.Scope, "sam"}, admin: p, reviewer: Principal{p.Scope, "zoe"}, visitor: Principal{p.Scope, "bot"}}
	return seedReleaseActors(t, f, audience, snapshot)
}
func seedReleaseActors(t *testing.T, f releaseCase, audience, snapshot string) releaseCase {
	t.Helper()
	s := f.store
	mustWrite(t, s, f.visitor, func(tx *Tx) error {
		r, err := tx.CreateThread(NewThread{Title: "Public findings"})
		f.release.Target = r.ID
		return err
	})
	mustWrite(t, s, f.proposer, func(tx *Tx) error {
		th, err := tx.CreateThread(NewThread{Title: "Private pilot name", Private: true, Members: []string{f.admin.User}})
		if err != nil {
			return err
		}
		post, err := tx.Post(th.ID, NewPost{Intent: "result", Text: "private-canary individual interview"})
		if err != nil {
			return err
		}
		r, err := tx.ProposeRelease(post.ID, NewRelease{Revision: 1, Target: f.release.Target, Audience: audience, AgentSnapshot: snapshot, Summary: "40 people lost an invite destination.", Limitation: "A sample of returning users only."})
		if err != nil {
			return err
		}
		if !tx.get("releases", r.ID, &f.release) {
			return ErrMissing
		}
		return nil
	})
	return f
}
func (f releaseCase) respond(t *testing.T, p Principal, accept bool) error {
	t.Helper()
	return f.store.Write(t.Context(), p, func(tx *Tx) error {
		_, err := tx.DecideRelease(f.release.ID, Response{Accept: accept, Digest: f.release.Digest})
		return err
	})
}
func TestReviewedReleaseAndWithdrawal(t *testing.T) {
	f := seedRelease(t, "openai")
	s, r := f.store, f.release
	mustWrite(t, s, f.admin, func(tx *Tx) error {
		if _, err := tx.GrantReview(r.Thread, f.reviewer.User, "CASE-100"); err != nil {
			return err
		}
		page, err := tx.Forum(ForumQuery{Thread: r.Thread})
		if err != nil || len(page.Releases) != 1 || page.Releases[0].Digest != r.Digest {
			t.Fatal(page, err)
		}
		return nil
	})
	mustWrite(t, s, f.reviewer, func(tx *Tx) error {
		page, err := tx.Forum(ForumQuery{Thread: r.Thread, Purpose: "Check source"})
		if err != nil || page.Discussion == nil || len(page.Releases) != 0 {
			t.Fatal(page, err)
		}
		_, err = tx.ProposeRelease(r.Source, r.NewRelease)
		if !errors.Is(err, ErrMissing) {
			t.Fatal("inspection allowed release", err)
		}
		return nil
	})
	for _, p := range []Principal{f.reviewer, f.visitor, f.proposer, seed(t, s)} {
		if err := f.respond(t, p, true); !errors.Is(err, ErrMissing) && !errors.Is(err, ErrDenied) {
			t.Fatal(p, err)
		}
	}
	// Identical and different idempotency keys still grant a single release.
	var wg sync.WaitGroup
	wins := make(chan bool, 8)
	for range 8 {
		wg.Go(func() {
			err := f.respond(t, f.admin, true)
			if err == nil {
				wins <- true
			} else if !errors.Is(err, ErrConflict) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if len(wins) != 1 {
		t.Fatal("accepted responses", len(wins))
	}
	var output, child string
	rejectPrivate := func(v any) {
		t.Helper()
		raw, _ := json.Marshal(v)
		for _, bad := range []string{"private-canary", "Private pilot name", r.ID, r.Thread, r.Source, `"sam"`, `"alex"`, r.Digest} {
			if strings.Contains(string(raw), bad) {
				t.Fatalf("private identifier %q escaped", bad)
			}
		}
	}
	mustWrite(t, s, f.visitor, func(tx *Tx) error {
		page, err := tx.Forum(ForumQuery{Thread: r.Target})
		if err != nil || len(page.Topics) != 1 || page.Discussion == nil || len(page.Discussion.Posts) != 1 {
			t.Fatal(page, err)
		}
		rejectPrivate(page)
		rejectPrivate(tx.Events("", 0, 500))
		pub := page.Discussion.Posts[0]
		output = pub.ID
		if !pub.Reviewed || pub.Author != "ensemble-system" || pub.Route != "openai" || !pub.AllowAgents || pub.Text != r.render().Text {
			t.Fatal(pub)
		}
		if tx.eligible([]string{output}, delivery{Workspace: true, Provider: "anthropic"}) || !tx.eligible([]string{output}, delivery{Workspace: true, Provider: "openai"}) {
			t.Fatal("audience mismatch")
		}
		c, err := tx.Post(r.Target, NewPost{Text: "A public follow-up", Intent: "challenge", References: []string{output}, AllowAgents: true})
		child = c.ID
		if err != nil {
			return err
		}
		if _, err = tx.AnswerChallenge(child, Disposition{Claim: output, Outcome: "withdrawn", Reason: "Confirmed the aggregate"}); !errors.Is(err, ErrDenied) {
			t.Fatal("service withdrew its own challenge", err)
		}
		return nil
	})
	// The public response has its own author. Use a reviewer outside
	// the private discussion to keep the private identity canaries.
	publicAdmin := Principal{f.admin.Scope, "public-reviewer"}
	mustWrite(t, s, f.admin, func(tx *Tx) error {
		tx.save("members", publicAdmin.User, Member{ID: publicAdmin.User, Name: "Public reviewer", Role: "admin"})
		return nil
	})
	mustWrite(t, s, publicAdmin, func(tx *Tx) error {
		_, err := tx.AnswerChallenge(child, Disposition{Claim: output, Outcome: "addressed", Reason: "The released aggregate matches the reviewed evidence"})
		return err
	})
	if err := s.Write(t.Context(), f.proposer, func(tx *Tx) error {
		_, err := tx.ProposeRelease(r.Source, r.NewRelease)
		return err
	}); !errors.Is(err, ErrConflict) {
		t.Fatal("duplicate proposal", err)
	}
	id := makeMission(t, s, f.visitor, 1000, true)
	j := take(t, s, f.visitor, 0)
	rejectPrivate(j)
	if len(j.Posts) != 2 || !slices.Contains(j.Mission.Context, output) || !slices.Contains(j.Mission.Context, child) {
		t.Fatal(j.Mission.Context)
	}
	var head int64
	mustWrite(t, s, f.visitor, func(tx *Tx) error { head = tx.BoardHead(); return nil })
	mustWrite(t, s, f.admin, func(tx *Tx) error {
		_, err := tx.Hold(r.Source, "Source was withdrawn")
		return err
	})
	if err := s.Renew(t.Context(), j); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	d := inspect(t, s, f.visitor, id)
	if d.Mission.Withheld != 1 || d.Mission.State != "paused" || len(d.Tasks) != 0 {
		t.Fatal(d.Mission)
	}
	mustWrite(t, s, f.visitor, func(tx *Tx) error {
		page, err := tx.Forum(ForumQuery{Thread: r.Target})
		if err != nil || page.Discussion == nil || len(page.Discussion.Posts) != 3 || tx.BoardHead() <= head {
			t.Fatal(page, err)
		}
		for _, v := range page.Discussion.Posts {
			if !v.Held || v.Text != "[Withheld for review]" {
				t.Fatal(v)
			}
		}
		if tx.eligible([]string{child}, delivery{Workspace: true}) {
			t.Fatal("dependent post remained eligible")
		}
		rejectPrivate(page)
		return nil
	})
}

func TestReleaseRejectsChangedTerms(t *testing.T) {
	for _, name := range []string{"text", "audience", "source", "target", "expired", "suspended", "members", "freeze", "other digest"} {
		t.Run(name, func(t *testing.T) {
			f := seedRelease(t, "workspace")
			s, r := f.store, f.release
			mustWrite(t, s, f.admin, func(tx *Tx) error {
				switch name {
				case "text", "audience":
					edited := r
					if name == "text" {
						edited.Summary = "Replacement"
					} else {
						edited.Audience = "all"
					}
					tx.save("releases", r.ID, edited)
				case "source":
					_, err := tx.Hold(r.Source, "Check the source again")
					return err
				case "target":
					var dst Thread
					tx.get("threads", r.Target, &dst)
					dst.Title = "Changed"
					tx.save("threads", dst.ID, dst)
				case "expired":
					tx.Now = tx.Now.Add(16 * time.Minute)
					if _, err := tx.DecideRelease(r.ID, Response{Accept: true, Digest: r.Digest}); !errors.Is(err, ErrConflict) {
						t.Fatal(err)
					}
					return nil
				case "suspended":
					_, err := tx.ChangeAccess(f.proposer.User, SafetyChange{Action: "suspend", Reason: "Review"})
					return err
				case "members":
					var src Thread
					tx.get("threads", r.Thread, &src)
					src.Members = []string{f.proposer.User}
					src.Revision++
					tx.save("threads", src.ID, src)
				case "freeze":
					if _, err := tx.Safety(SafetyChange{Action: "freeze", Reason: "Review"}); err != nil {
						return err
					}
					_, err := tx.Safety(SafetyChange{Action: "reopen", Reason: "Done", Revision: tx.Workspace.Revision})
					return err
				case "other digest":
					f.release.Digest = Digest([]byte("other"))
				}
				return nil
			})
			if name != "expired" {
				if err := f.respond(t, f.admin, true); !errors.Is(err, ErrConflict) && !errors.Is(err, ErrMissing) {
					t.Fatal("stale approval", err)
				}
			}
			mustWrite(t, s, f.visitor, func(tx *Tx) error {
				page, err := tx.Forum(ForumQuery{Thread: r.Target})
				if err != nil || page.Discussion == nil || len(page.Discussion.Posts) > 0 {
					t.Fatal(page, err)
				}
				return nil
			})
		})
	}
}

func TestSeparateApproversAndExactAudience(t *testing.T) {
	d := deployment()
	d.Members[3].Role = "admin"
	s := install(t, database(t), d, false)
	first := Principal{d.Scope, "admin"}
	second := Principal{d.Scope, "other"}
	var src, dst, id string
	mustWrite(t, s, first, func(tx *Tx) error {
		r, err := tx.CreateThread(NewThread{Title: "Overview"})
		if err != nil {
			return err
		}
		dst = r.ID
		th, err := tx.CreateThread(NewThread{Private: true, Title: "Private test", Members: []string{second.User}})
		if err != nil {
			return err
		}
		p, err := tx.Post(th.ID, NewPost{Intent: "result", Text: "Sensitive observations"})
		if err != nil {
			return err
		}
		src = p.ID
		_, err = tx.ProposeRelease(src, NewRelease{Revision: 1, Target: dst, Audience: "workspace", Summary: "A majority returned.", Limitation: "Opt-in responses."})
		if err != nil {
			return err
		}
		view, err := tx.Forum(ForumQuery{Thread: th.ID})
		if err != nil || len(view.Releases) != 1 || view.Releases[0].Rendered != view.Releases[0].render().Text {
			t.Fatal(view, err)
		}
		rec := view.Releases[0]
		id = rec.ID
		if _, err = tx.DecideRelease(id, Response{Accept: true, Digest: rec.Digest}); !errors.Is(err, ErrDenied) {
			t.Fatal("self approval", err)
		}
		public, err := tx.Forum(ForumQuery{PublicOnly: true})
		if err != nil || len(public.Topics) != 1 || public.Discussion != nil || len(public.Releases) > 0 {
			t.Fatal(public, err)
		}
		return nil
	})
	mustWrite(t, s, second, func(tx *Tx) error {
		var r Release
		if !tx.get("releases", id, &r) {
			return ErrMissing
		}
		if _, err := tx.DecideRelease(id, Response{Digest: r.Digest}); err != nil {
			return err
		}
		if _, err := tx.DecideRelease(id, Response{Accept: true, Digest: r.Digest}); !errors.Is(err, ErrConflict) {
			t.Fatal("replayed denial", err)
		}
		view, err := tx.Forum(ForumQuery{Thread: dst})
		if err != nil || view.Discussion == nil || len(view.Discussion.Posts) != 0 {
			t.Fatal("decline delivered content")
		}
		return nil
	})
	for _, test := range []struct {
		scope, route string
		allow        bool
	}{{"workspace", "", false}, {"local", "local", true}, {"openai", "openai", true}, {"anthropic", "anthropic", true}, {"models", "models", true}, {"all", "", true}} {
		r := NewRelease{Audience: test.scope, Summary: "Aggregate", Limitation: "Test"}
		p := r.render()
		if p.Route != test.route || p.AllowAgents != test.allow || len(p.References) > 0 {
			t.Fatal(test, p)
		}
	}
}
