package core

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestHistoryScopeAndContinuation(t *testing.T) {
	s := database(t)
	p, q := seed(t, s), seed(t, s)
	member := Principal{p.Scope, "sam"}
	foreign := makeMission(t, s, q, 100, false)
	mustWrite(t, s, p, func(tx *Tx) error {
		attentionHistory(tx, 260)
		// Exercise stable ties, last updates, masking, and literal Unicode search.
		tx.exec(`UPDATE isa.missions SET data=data||jsonb_build_object(
        'state',CASE WHEN id='job_100' THEN 'publishing' ELSE 'running' END,
        'mode','local','localModel',CASE WHEN id='job_2' THEN 'test' ELSE '' END,
        'goal',CASE WHEN id='job_1' THEN 'Title withdrawn' ELSE 'Équipe 20%_OFF' END,
        'result','never index result text','updated',$1::timestamptz)
        WHERE id IN ('job_1','job_2','job_100')`, tx.Now)
		for i := range 18 {
			m := Mission{ID: fmt.Sprintf("tie_%02d", i), State: "delivered", Revision: 1, Owner: p.User, Goal: "Repeated start", Mode: Local, Created: tx.Now}
			tx.putMission(&m)
		}
		return tx.failure
	})
	read := func(as Principal, query HistoryQuery) HistoryPage {
		t.Helper()
		var page HistoryPage
		if err := s.View(t.Context(), as, func(tx *Tx) error {
			var err error
			page, err = tx.History(query)
			return err
		}); err != nil {
			t.Fatalf("%+v: %v", query, err)
		}
		return page
	}
	first := read(p, HistoryQuery{})
	if len(first.Items) != HistoryLimit || first.Next != "tie_02" || first.Items[0].ID != "tie_17" {
		t.Fatal("unstable tie order", first.Next)
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		m, err := tx.Mission("job_240")
		if err != nil {
			return err
		}
		tx.putMission(&m)
		return tx.failure
	})
	second := read(p, HistoryQuery{After: first.Next})
	if len(second.Items) != HistoryLimit || second.Items[1].ID != "tie_00" || second.Items[2].ID != "job_260" {
		t.Fatal("marker drift", second.Next)
	}
	all := map[string]bool{}
	for a := first; ; a = read(p, HistoryQuery{After: a.Next}) {
		for _, m := range a.Items {
			if all[m.ID] || m.Owner == "" || m.Created.IsZero() || m.Updated.IsZero() {
				t.Fatal("invalid history entry", m.ID)
			}
			all[m.ID] = true
		}
		if a.Next == "" {
			break
		}
	}
	if len(all) != 278 || all[foreign] {
		t.Fatal("incomplete or foreign history", len(all))
	}
	for _, sample := range []struct {
		who  Principal
		in   HistoryQuery
		want int
	}{
		{p, HistoryQuery{Search: " ÉQUIPE 20%_off "}, 2},
		{p, HistoryQuery{Search: "%"}, 2},
		{p, HistoryQuery{Search: "title withdrawn"}, 0},
		{p, HistoryQuery{Search: "result text"}, 0},
		{p, HistoryQuery{Search: "On-device"}, 1},
		{p, HistoryQuery{Search: "publishing"}, 1},
		{p, HistoryQuery{Search: foreign}, 0},
		{p, HistoryQuery{Running: true}, 3},
		{member, HistoryQuery{Mine: true}, 2},
		{member, HistoryQuery{Running: true, Mine: true, Search: "Équipe"}, 1},
		{q, HistoryQuery{Search: "Équipe"}, 0},
	} {
		if rows := read(sample.who, sample.in); len(rows.Items) != sample.want {
			t.Fatal(sample, len(rows.Items))
		}
	}
	held := read(p, HistoryQuery{Search: "job_1", Running: true}).Items
	if len(held) != 2 || held[1].Goal != "" || !held[1].Withheld {
		t.Fatal("unmasked held title", held)
	}
	if err := s.View(t.Context(), p, func(tx *Tx) error {
		for _, query := range []HistoryQuery{{After: foreign}, {Mine: true, After: "job_100"}, {Search: "different", After: first.Next}, {Running: true, After: first.Next}} {
			if _, err := tx.History(query); !errors.Is(err, ErrMissing) {
				t.Fatal("inaccessible marker", query, err)
			}
		}
		for _, query := range []HistoryQuery{{After: "?"}, {Search: strings.Repeat("x", 241)}, {Search: "bad\x00"}} {
			if _, err := tx.History(query); !errors.Is(err, ErrInvalid) {
				t.Fatal("invalid filter", query, err)
			}
		}
		ms := tx.Missions()
		if len(ms) != 200 || ms[0].ID != "job_240" {
			t.Fatal("most recently touched", len(ms))
		}
		for _, m := range ms {
			if m.ID == "job_1" && m.Goal != "Withheld mission" {
				t.Fatal("recent title")
			}
		}
		return tx.failure
	}); err != nil {
		t.Fatal(err)
	}
}

func TestHistoryBurst(t *testing.T) {
	if os.Getenv("ISA_SCALE_TEST") != "yes" {
		t.Skip("make scale")
	}
	s := database(t)
	p := seed(t, s)
	rollback := errors.New("end history test")
	err := s.Write(t.Context(), p, func(tx *Tx) error {
		tx.exec("SET LOCAL plan_cache_mode=force_generic_plan")
		attentionHistory(tx, 35000)
		tx.exec(`UPDATE isa.missions SET data=data||'{"state":"running"}'::jsonb WHERE id IN ('job_2','job_100','job_34000')`)
		if tx.failure != nil {
			return tx.failure
		}
		read := func() int64 {
			var n int64
			tx.read(`SELECT sum(coalesce(idx_tup_fetch,0)+seq_tup_read)::bigint FROM pg_stat_xact_user_tables WHERE schemaname='isa' AND relname IN ('missions','owner_attention')`, &n)
			return n
		}
		before := read()
		ms := tx.Missions()
		recent := read() - before
		t.Logf("35,000 missions · %d most recent · %d row reads", len(ms), recent)
		if len(ms) != 200 || recent > 500 {
			t.Error("recent history scan", recent)
		}
		for _, test := range []struct {
			owner string
			input HistoryQuery
			size  int
		}{
			{"alex", HistoryQuery{After: "job_75"}, 16},
			{"alex", HistoryQuery{Running: true}, 3},
			{"sam", HistoryQuery{Mine: true, After: "job_200"}, 1},
			{"sam", HistoryQuery{Mine: true, Running: true}, 2},
			{"zoe", HistoryQuery{Mine: true}, 0},
		} {
			tx.Actor.ID = test.owner
			before = read()
			page, err := tx.History(test.input)
			if err != nil {
				return err
			}
			n := read() - before
			t.Logf("35,000 missions · %+v · %d items · %d row reads", test.input, len(page.Items), n)
			if len(page.Items) != test.size || n > 150 {
				t.Error("unbounded filtered history", test, n, len(page.Items))
			}
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
}
