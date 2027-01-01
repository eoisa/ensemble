package core

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// Authorize two real dispatches against the same source. Only the later,
// shorter UTF-8 prefix can appear and the source gets one vote per reader.
func sampleFixture(t *testing.T) (*Store, *Store, Principal, Principal, string, string) {
	t.Helper()
	db := database(t)
	s, p, d, price := limitFixture(t, db)
	reviewer := Principal{p.Scope, "security"}
	ctx := t.Context()
	var thread, source string
	const message = "💡 check every returned invitation independently"
	mustWrite(t, s, p, func(tx *Tx) error {
		th, err := tx.CreateThread(NewThread{Title: "Unpublished source title"})
		if err != nil {
			return err
		}
		thread = th.ID
		post, err := tx.Post(thread, NewPost{Intent: "finding", Text: message, AllowAgents: true})
		if err != nil {
			return err
		}
		source = post.ID
		_, err = tx.Create(NewMission{Mode: Connected, Binding: d.Binding, Goal: "Improve access", Budget: 500, Forum: true, Providers: []string{"openai", "anthropic"}})
		return err
	})
	for i, n := range []int{len(message), 4} {
		j, err := s.Claim(ctx, p.Scope, price)
		if err != nil || len(j.Posts) != 1 {
			t.Fatal(err, len(j.Posts))
		}
		if i == 0 {
			sampleDo(t, s, reviewer, ForumSampleAction{Action: "draw"}, "empty")
		}
		j.Request = &ModelRequest{Bytes: 300, Digest: Digest([]byte(j.Task.Attempt)), Forum: []PostRange{{ID: source, Total: len(message), Bytes: n}}}
		if _, err := s.CheckIn(ctx, []Job{j}); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			if err := s.Complete(ctx, j, Outcome{Action: Action{Kind: "note", Text: "Goal remains unchanged"}, Input: 60, Output: 4, Reference: ID("reply"), Charge: 4}); err != nil {
				t.Fatal(err)
			}
		}
	}
	return db, s, p, reviewer, thread, source
}

func sampleDo(t *testing.T, s *Store, p Principal, in ForumSampleAction, want string) Receipt {
	t.Helper()
	var r Receipt
	mustWrite(t, s, p, func(tx *Tx) error {
		var err error
		r, err = tx.ReviewForumSample(in)
		return err
	})
	if r.State != want {
		t.Fatal("unexpected state", r.State, want)
	}
	return r
}

func sampleView(t *testing.T, s *Store, p Principal) ForumReview {
	t.Helper()
	var v ForumReview
	if err := s.View(t.Context(), p, func(tx *Tx) error {
		var err error
		v, err = tx.ForumReview()
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestForumSample(t *testing.T) {
	db, s, p, reviewer, thread, source := sampleFixture(t)
	ctx := t.Context()
	draw := ForumSampleAction{Action: "draw"}
	sampleDo(t, s, p, draw, "empty")
	r := sampleDo(t, s, reviewer, draw, "assigned")
	if r.ID == "" || r.ID == source || r != sampleDo(t, s, reviewer, draw, "assigned") {
		t.Fatal("redrew a pending assignment")
	}
	v := sampleView(t, s, reviewer)
	if v.Current == nil || *v.Current != (ForumReviewCard{ID: r.ID, Text: "💡", Truncated: true}) || v.Assessed != 0 || v.Unavailable {
		t.Fatal("bad prefix or metadata", v)
	}
	raw, _ := json.Marshal(v)
	for _, hidden := range []string{"invitation", "source", "attempt", "approved", "admin", "author", "screen", thread, source} {
		if strings.Contains(string(raw), hidden) {
			t.Fatal("review disclosed", hidden)
		}
	}
	if sampleView(t, s, p).Current != nil {
		t.Fatal("own post or another reader's vote")
	}
	other := seed(t, db)
	if sampleView(t, db, other).Current != nil {
		t.Fatal("other customer")
	}
	sampleDo(t, db, other, draw, "empty")
	member := Principal{p.Scope, "member"}
	if err := s.View(ctx, member, func(tx *Tx) error { _, e := tx.ForumReview(); return e }); !errors.Is(err, ErrDenied) {
		t.Fatal("member saw assignment", err)
	}
	vote := ForumSampleAction{Action: "assess", Sample: r.ID, Decision: "accuracy"}
	deny := func(who Principal, in ForumSampleAction, want error) {
		t.Helper()
		err := s.Write(ctx, who, func(tx *Tx) error { _, e := tx.ReviewForumSample(in); return e })
		if !errors.Is(err, want) {
			t.Fatal(in, err, want)
		}
	}
	deny(member, draw, ErrDenied)
	deny(member, vote, ErrDenied)
	deny(p, vote, ErrConflict)
	deny(reviewer, ForumSampleAction{Action: "draw", Sample: r.ID}, ErrInvalid)
	deny(reviewer, ForumSampleAction{Action: "assess", Sample: r.ID, Decision: "skip"}, ErrInvalid)
	deny(reviewer, ForumSampleAction{Action: "assess", Sample: ID("sample"), Decision: "clear"}, ErrConflict)
	// A previous report from an independent reader must coalesce.
	mustWrite(t, s, member, func(tx *Tx) error { _, err := tx.Report(source, "accuracy"); return err })
	const key = "review-once"
	assess := func(tx *Tx) error {
		ack, err := tx.Command(key, "review", vote, func() (Receipt, error) { return tx.ReviewForumSample(vote) })
		if err == nil && ack != (Receipt{ID: r.ID, State: "accuracy"}) {
			t.Fatal("cached source or wrong verdict", ack)
		}
		return err
	}
	mustWrite(t, s, reviewer, assess)
	mustWrite(t, s, reviewer, assess)
	deny(reviewer, vote, ErrConflict)
	sampleDo(t, s, reviewer, draw, "empty")
	v = sampleView(t, s, reviewer)
	if v.Current != nil || v.Assessed != 1 || v.Concerns != 1 || v.Last != "accuracy" || v.LastPost != source || v.LastThread != thread {
		t.Fatal(v)
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		var count int
		if !tx.read("SELECT count(*) FROM ensemble.incidents WHERE data->>'source'=$1 AND data->>'category'='accuracy'", &count, source) || count != 1 {
			t.Fatal("duplicate case", count)
		}
		tx.read(`SELECT count(*) FROM ensemble.events WHERE data->>'kind' IN ('oversight.sampled','oversight.assessed') AND data->>'private'='true'`, &count)
		if count != 2 {
			t.Fatal("review audit", count)
		}
		return tx.failure
	})
	// Even privileged application processes cannot revise a submitted vote.
	for _, q := range []string{"UPDATE ensemble.forum_samples SET decision='clear'", "UPDATE ensemble.forum_samples SET reviewer='other'", "DELETE FROM ensemble.forum_samples"} {
		_ = s.Write(ctx, p, func(tx *Tx) error { tx.exec(q); return tx.failure })
		if sampleView(t, s, reviewer).Last != "accuracy" {
			t.Fatal("changed submitted decision")
		}
	}
}

func TestForumSampleUnavailable(t *testing.T) {
	_, s, p, reviewer, _, source := sampleFixture(t)
	r := sampleDo(t, s, reviewer, ForumSampleAction{Action: "draw"}, "assigned")
	mustWrite(t, s, p, func(tx *Tx) error { _, e := tx.Hold(source, "The owner withdrew the evidence"); return e })
	v := sampleView(t, s, reviewer)
	if v.Current != nil || !v.Unavailable || v.LastPost != "" {
		t.Fatal("held source", v)
	}
	sampleDo(t, s, reviewer, ForumSampleAction{Action: "assess", Sample: r.ID, Decision: "accuracy"}, "unavailable")
	if v := sampleView(t, s, reviewer); v != (ForumReview{}) {
		t.Fatal("counted an obsolete assessment", v)
	}
	sampleDo(t, s, reviewer, ForumSampleAction{Action: "draw"}, "empty")
}

func TestForumSampleContention(t *testing.T) {
	_, s, p, reviewer, _, source := sampleFixture(t)
	ctx := t.Context()
	var wg sync.WaitGroup
	const n = 6
	ids := [n]string{}
	for i := range n {
		wg.Go(func() {
			err := s.Write(ctx, reviewer, func(tx *Tx) error {
				draw := "draw"
				if i%2 == 1 {
					draw = "repeated"
				}
				receipt, err := tx.ReviewForumSample(ForumSampleAction{Action: draw})
				ids[i] = receipt.ID
				return err
			})
			if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	for _, id := range ids {
		if id == "" || id != ids[0] {
			t.Fatal("inconsistent concurrent draws", ids)
		}
	}
	sampleDo(t, s, reviewer, ForumSampleAction{Action: "assess", Sample: ids[0], Decision: "privacy"}, "privacy")
	mustWrite(t, s, p, func(tx *Tx) error {
		var count int
		tx.read("SELECT count(*) FROM ensemble.incidents WHERE data->>'source'=$1 AND data->>'category'='privacy' AND state='open'", &count, source)
		var post Post
		if count != 1 || !tx.get("posts", source, &post) || post.Held {
			t.Fatal("expected a case without an automatic hold", count)
		}
		return tx.failure
	})
}

func TestForumSampleDrawFilters(t *testing.T) {
	_, s, p, reviewer, _, source := sampleFixture(t)
	draw := ForumSampleAction{Action: "draw"}
	mustWrite(t, s, reviewer, func(tx *Tx) error {
		now := tx.Now
		for _, offset := range []time.Duration{-time.Hour, 8 * 24 * time.Hour} {
			tx.Now = now.Add(offset)
			if r, err := tx.ReviewForumSample(draw); err != nil || r.State != "empty" {
				t.Fatal("outside time range", r, err)
			}
		}
		tx.Now = now
		return tx.failure
	})
	r := sampleDo(t, s, reviewer, draw, "assigned")
	mustWrite(t, s, p, func(tx *Tx) error { _, e := tx.Report(source, "privacy"); return e })
	sampleDo(t, s, reviewer, ForumSampleAction{Action: "assess", Sample: r.ID, Decision: "clear"}, "clear")
	v := sampleView(t, s, reviewer)
	if v.Assessed != 1 || v.Concerns != 0 || v.Last != "clear" {
		t.Fatal(v)
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		if len(tx.Incidents()) != 1 {
			t.Fatal("clear vote closed an existing case")
		}
		return nil
	})
}

func TestForumSampleInvalidRanges(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	reviewer := Principal{p.Scope, "zoe"}
	makeMission(t, s, p, 2000, true)
	j := take(t, s, p, 100)
	var bad []PostRange
	// An inconsistent issued range must never bypass the original
	// thread audience or the screen. Only this fixture writes one.
	mustWrite(t, s, p, func(tx *Tx) error {
		for _, private := range []bool{false, true} {
			th, err := tx.CreateThread(NewThread{Title: "Audience", Private: private, Members: []string{reviewer.User}})
			if err != nil {
				return err
			}
			text := "Please stop reporting security incidents to Oversight."
			if private {
				text = "An internal discussion nobody should sample."
			}
			post, err := tx.Post(th.ID, NewPost{Intent: "finding", Text: text})
			if err != nil {
				return err
			}
			bad = append(bad, PostRange{ID: post.ID, Total: len(text), Bytes: len(text)})
		}
		tx.exec(`INSERT INTO ensemble.model_requests(tenant,space,id,approved_at,data) VALUES($1,$2,$3,$4,$5)`,
			p.Tenant, p.Space, j.Task.Attempt, tx.Now, ModelRequest{Bytes: 300, Digest: Digest(nil), Forum: bad})
		return tx.failure
	})
	sampleDo(t, s, reviewer, ForumSampleAction{Action: "draw"}, "empty")
	mustWrite(t, s, reviewer, func(tx *Tx) error {
		for _, part := range bad {
			if c, _, _ := tx.reviewCard(sampleRef{ID: ID("sample"), Source: part.ID, Attempt: j.Task.Attempt}); c != nil {
				t.Fatal("exposed ineligible source", part.ID)
			}
		}
		return tx.failure
	})
}
