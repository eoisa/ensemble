package core

import (
	"errors"
	"testing"
	"time"
)

// All approvals tie on time. A private range fills a whole window.
// Newer approvals arrive between draws, including another copy of a
// previously assigned source. No model or profile is contacted.
func TestForumEarlier(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	reviewer := Principal{p.Scope, "zoe"}
	author := Principal{p.Scope, "sam"}
	mission := makeMission(t, s, p, 2000, true)
	other := seed(t, s)
	var current, old, last, hidden PostRange
	mustWrite(t, s, author, func(tx *Tx) error {
		add := func(text string, private bool) PostRange {
			thread, err := tx.CreateThread(NewThread{Title: "Sample", Private: private, Members: []string{p.User, reviewer.User}})
			if err != nil {
				t.Fatal(err)
			}
			post, err := tx.Post(thread.ID, NewPost{Intent: "finding", Text: text, AllowAgents: !private})
			if err != nil {
				t.Fatal(err)
			}
			return PostRange{ID: post.ID, Total: len(text), Bytes: len(text)}
		}
		current = add("Current receipt", false)
		old = add("Older receipt", false)
		last = add("Final receipt", false)
		hidden = add("Restricted finding", true)
		return tx.failure
	})
	var at time.Time
	insert := func(lo, hi int) {
		t.Helper()
		mustWrite(t, s, p, func(tx *Tx) error {
			if at.IsZero() {
				at = tx.Now.Add(-time.Hour)
			}
			tx.exec(`INSERT INTO ensemble.expenses(tenant,space,id,mission,data)
 SELECT $1,$2,k,$3,$4::jsonb||jsonb_build_object('id',k,'task',k,'attempt',k)
 FROM (SELECT 'history_'||lpad(i::text,5,'0') k FROM generate_series($5::int,$6::int) i) s`,
				p.Tenant, p.Space, mission, Expense{Mission: mission, Provider: "local/drill", State: "settled", At: at}, lo, hi)
			tx.exec(`INSERT INTO ensemble.exposures(tenant,space,id,data)
 SELECT $1,$2,k,$3::jsonb||jsonb_build_object('id',k,'task',k,'attempt',k)
 FROM (SELECT 'history_'||lpad(i::text,5,'0') k FROM generate_series($4::int,$5::int) i) s`,
				p.Tenant, p.Space, Exposure{Mission: mission, Provider: "local/drill", At: at, Revision: 1}, lo, hi)
			clipped := old
			clipped.Bytes = 5
			tx.exec(`INSERT INTO ensemble.model_requests(tenant,space,id,approved_at,data)
 SELECT $1,$2,'history_'||lpad(i::text,5,'0'),$3,jsonb_build_object('bytes',500,'digest',repeat('0',64),
    'forum', jsonb_build_array(CASE WHEN i>257 THEN $4::jsonb WHEN i>129 THEN $5::jsonb
      WHEN i=1 THEN $6::jsonb WHEN i=129 THEN $7::jsonb ELSE $8::jsonb END))
 FROM generate_series($9::int,$10::int) i`, p.Tenant, p.Space, at, current, hidden, last, clipped, old, lo, hi)
			return tx.failure
		})
	}
	insert(1, 385)
	action := ForumSampleAction{Action: "earlier"}
	draw := func(actor Principal, state string) Receipt {
		t.Helper()
		return sampleDo(t, s, actor, action, state)
	}
	vote := func(actor Principal, r Receipt) {
		t.Helper()
		sampleDo(t, s, actor, ForumSampleAction{Action: "assess", Sample: r.ID, Decision: "clear"}, "clear")
	}
	excerpt := func(actor Principal, want string, clip bool) {
		t.Helper()
		v := sampleView(t, s, actor)
		if v.Current == nil || v.Current.Text != want || v.Current.Truncated != clip {
			t.Fatal("wrong window", v)
		}
	}
	sampleDo(t, s, other, action, "earlier_end")
	if err := s.Write(t.Context(), author, func(tx *Tx) error { _, e := tx.ReviewForumSample(action); return e }); !errors.Is(err, ErrDenied) {
		t.Fatal("member could draw", err)
	}
	recent := ForumSampleAction{Action: "draw"}
	a := sampleDo(t, s, reviewer, recent, "assigned")
	if r := draw(reviewer, "assigned"); r.ID != a.ID {
		t.Fatal("mode switch bypassed open card")
	}
	excerpt(reviewer, "Current receipt", false)
	vote(reviewer, a)
	sampleDo(t, s, reviewer, recent, "empty")
	draw(reviewer, "earlier_more")
	draw(p, "earlier_more")
	insert(386, 513)
	b := draw(reviewer, "assigned")
	excerpt(reviewer, "Older", true)
	if r := sampleDo(t, s, reviewer, recent, "assigned"); r.ID != b.ID {
		t.Fatal("skipped earlier card")
	}
	vote(reviewer, b)
	c := draw(reviewer, "assigned")
	excerpt(reviewer, "Final receipt", false)
	vote(reviewer, c)
	// A second identity has independent position and assessment history.
	d := draw(p, "assigned")
	excerpt(p, "Older", true)
	vote(p, d)
	// A new walk begins just behind the current 128. Neither the repeated
	// source nor the private window should ever produce a card.
	draw(reviewer, "earlier_more")
	draw(reviewer, "earlier_more")
	draw(reviewer, "earlier_more")
	draw(reviewer, "earlier_end")
	mustWrite(t, s, p, func(tx *Tx) error {
		tx.Now = at.Add(8 * 24 * time.Hour)
		if r, e := tx.ReviewForumSample(action); e != nil || r.State != "earlier_end" {
			t.Fatal("expired cursor", r, e)
		}
		for _, in := range []ForumSampleAction{{Action: "earlier", Sample: b.ID}, {Action: "earlier", Decision: "clear"}} {
			if _, e := tx.ReviewForumSample(in); !errors.Is(e, ErrInvalid) {
				t.Fatal("reviewer chose position", e)
			}
		}
		return tx.failure
	})
}
