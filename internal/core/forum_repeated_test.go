package core

import (
	"errors"
	"testing"
	"time"
)

// Reuse priority must behave like ordinary sampling once a card exists,
// including rechecking the latest byte range and the original audience.
func TestForumRepeatedReview(t *testing.T) {
	_, s, author, reviewer, _, _ := sampleFixture(t)
	ranked := ForumSampleAction{Action: "repeated"}
	sampleDo(t, s, author, ranked, "no_repeats")
	got := sampleDo(t, s, reviewer, ranked, "assigned")
	for _, action := range []string{"draw", "earlier", "repeated"} {
		if sampleDo(t, s, reviewer, ForumSampleAction{Action: action}, "assigned") != got {
			t.Fatal("pending sample replaced")
		}
	}
	if view := sampleView(t, s, reviewer); view.Current == nil || *view.Current != (ForumReviewCard{ID: got.ID, Text: "💡", Truncated: true}) {
		t.Fatal("wrong card", view)
	}
	sampleDo(t, s, reviewer, ForumSampleAction{Action: "assess", Sample: got.ID, Decision: "clear"}, "clear")
	sampleDo(t, s, reviewer, ranked, "no_repeats")
	sampleDo(t, s, reviewer, ForumSampleAction{Action: "draw"}, "empty")
}

func TestForumRepeatedPriority(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	other := seed(t, s)
	author := Principal{p.Scope, "sam"}
	m := makeMission(t, s, p, 2000, true)
	var frequent, twice, old, restricted, once PostRange
	mustWrite(t, s, author, func(tx *Tx) error {
		add := func(text string, private bool) PostRange {
			th, err := tx.CreateThread(NewThread{Title: "Repeated source", Private: private, Members: []string{p.User}})
			if err != nil {
				t.Fatal(err)
			}
			post, err := tx.Post(th.ID, NewPost{Intent: "finding", Text: text, AllowAgents: !private})
			if err != nil {
				t.Fatal(err)
			}
			return PostRange{ID: post.ID, Total: len(text), Bytes: len(text)}
		}
		frequent = add("First visible part and context", false)
		twice = add("Second public finding", false)
		old = add("Oldest source", false)
		restricted = add("Private evidence", true)
		once = add("Single request", false)
		return tx.failure
	})
	mustWrite(t, s, p, func(tx *Tx) error {
		at := tx.Now.Add(-time.Hour)
		tx.exec(`INSERT INTO ensemble.expenses(tenant,space,id,mission,data)
 SELECT $1,$2,k,$3,$4::jsonb||jsonb_build_object('id',k,'task',k,'attempt',k)
 FROM (SELECT 'reused_'||lpad(i::text,5,'0') k FROM generate_series(1,135) i) s`,
			p.Tenant, p.Space, m, Expense{Mission: m, Provider: "local/drill", State: "settled", At: at})
		tx.exec(`INSERT INTO ensemble.exposures(tenant,space,id,data)
 SELECT $1,$2,k,$3::jsonb||jsonb_build_object('id',k,'task',k,'attempt',k)
 FROM (SELECT 'reused_'||lpad(i::text,5,'0') k FROM generate_series(1,135) i) s`,
			p.Tenant, p.Space, Exposure{Mission: m, Provider: "local/drill", At: at, Revision: 1})
		// All timestamps tie. Seven older requests containing the same public
		// post would otherwise win. Repetition within one request never wins.
		clipped := frequent
		clipped.Bytes = 5
		tx.exec(`INSERT INTO ensemble.model_requests(tenant,space,id,approved_at,data)
 SELECT $1,$2,'reused_'||lpad(i::text,5,'0'),$3,jsonb_build_object('bytes',500,'digest',repeat('0',64),
    'forum', CASE WHEN i=129 THEN jsonb_build_array($9::jsonb,$9::jsonb,$9::jsonb,$9::jsonb)
     ELSE jsonb_build_array(CASE WHEN i<=7 THEN $4::jsonb WHEN i<130 THEN $5::jsonb
       WHEN i<132 THEN $6::jsonb WHEN i=135 THEN $7::jsonb ELSE $8::jsonb END) END)
 FROM generate_series(1,135) i`, p.Tenant, p.Space, at, old, restricted, twice, clipped, frequent, once)
		return tx.failure
	})
	ranked := ForumSampleAction{Action: "repeated"}
	sampleDo(t, s, other, ranked, "no_repeats")
	mustWrite(t, s, author, func(tx *Tx) error {
		if _, err := tx.ReviewForumSample(ranked); !errors.Is(err, ErrDenied) {
			t.Fatal("author lacks independent review access", err)
		}
		return tx.failure
	})
	for _, text := range []string{"First", "Second public finding"} {
		result := sampleDo(t, s, p, ranked, "assigned")
		card := sampleView(t, s, p).Current
		if card == nil || card.Text != text {
			t.Fatal(text, card)
		}
		sampleDo(t, s, p, ForumSampleAction{Action: "assess", Sample: result.ID, Decision: "clear"}, "clear")
	}
	sampleDo(t, s, p, ranked, "no_repeats")
	mustWrite(t, s, p, func(tx *Tx) error {
		for _, in := range []ForumSampleAction{{Action: "repeated", Decision: "clear"}, {Action: "repeated", Sample: once.ID}} {
			if _, err := tx.ReviewForumSample(in); !errors.Is(err, ErrInvalid) {
				t.Fatal(err)
			}
		}
		return tx.failure
	})
}
