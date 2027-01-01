package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestInspectionLog(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	other := seed(t, s)
	now := time.Date(2030, 7, 5, 12, 30, 0, 0, time.UTC)
	const purpose = "private-operator-justification"
	const hidden = "classified-body"
	query := func(pr Principal, q InspectionLogQuery, want error) InspectionLogPage {
		t.Helper()
		var log InspectionLogPage
		err := s.Write(t.Context(), pr, func(tx *Tx) error {
			tx.Now = now
			var err error
			log, err = tx.InspectionLog(q)
			return err
		})
		if !errors.Is(err, want) {
			t.Fatalf("inspection log error %v, want %v", err, want)
		}
		b, err := json.Marshal(log)
		if err != nil {
			t.Fatal(err)
		}
		for _, marker := range []string{purpose, hidden, "non-public-case", "case-reason", "forged-hint", "detail", "grantId"} {
			if strings.Contains(string(b), marker) {
				t.Fatal("leaked private field", marker)
			}
		}
		return log
	}
	empty := InspectionLogQuery{Purpose: purpose}
	for _, user := range []string{"sam", "zoe", "bot"} {
		query(Principal{p.Scope, user}, empty, ErrDenied)
		query(Principal{p.Scope, user}, InspectionLogQuery{Purpose: purpose, Viewers: true}, ErrDenied)
	}
	for _, bad := range []InspectionLogQuery{{}, {Purpose: "  "}, {Purpose: strings.Repeat("ø", 91)},
		{Purpose: purpose, Before: "-1"}, {Purpose: purpose, Before: "01"}, {Purpose: purpose, Before: "0"},
		{Purpose: purpose, Before: "9999999999999999999999"}} {
		query(p, bad, ErrInvalid)
	}
	viewers := InspectionLogQuery{Purpose: purpose, Viewers: true}
	if log := query(p, viewers, nil); log.Items == nil || len(log.Items) != 0 || !log.AsOf.Equal(now) {
		t.Fatal("first page or rejected request was logged", log)
	}
	if got := query(p, empty, nil); len(got.Items) != 0 || got.Next != "" {
		t.Fatal("saw log reads as thread reads", got)
	}
	mustWrite(t, s, other, func(tx *Tx) error {
		tx.record(Event{Kind: "private.inspected", Private: true, Subject: "foreign"})
		return nil
	})
	mustWrite(t, s, p, func(tx *Tx) error {
		tx.Now = now
		for i := range InspectionLimit + 3 {
			tx.record(Event{Kind: "private.inspected", Private: true, Actor: "alex", Subject: fmt.Sprintf("thread_%02d", i), Detail: hidden,
				Inspection: &Inspection{Role: "admin", Action: "forum", Participant: true}})
		}
		tx.record(Event{Kind: "private.inspected", Private: true, Subject: "legacy", Detail: "forged-hint"})
		tx.record(Event{Kind: "private.inspected", Actor: "zoe", Private: true, Subject: "topic", Detail: "case-reason",
			Inspection: &Inspection{Role: "security", Action: "incident", Grant: &Review{ID: "grantId", Case: "non-public-case", Expires: now.Add(-time.Hour)}}})
		tx.record(Event{Kind: "unrelated", Private: true, Detail: hidden})
		return nil
	})
	page := query(p, empty, nil)
	if len(page.Items) != InspectionLimit || page.Next == "" || page.Viewers {
		t.Fatal("missing inspections", page)
	}
	r := page.Items[0]
	if r.Access != "case" || r.Thread != "topic" || r.Action != "incident" || r.Actor != "zoe" || !r.At.Equal(now) {
		t.Fatal(r)
	}
	if page.Items[1].Access != "unknown" || page.Items[1].Action != "" {
		t.Fatal("inferred a grant", page.Items[1])
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		tx.record(Event{Kind: "private.inspected", Subject: "newer", Private: true, Inspection: &Inspection{Role: "admin", Action: "readers"}})
		return nil
	})
	older := query(p, InspectionLogQuery{Purpose: purpose, Before: page.Next}, nil)
	if older.Next != "" || len(older.Items) != 5 {
		t.Fatal("stale cursor skipped a row", older)
	}
	for i, item := range append(page.Items[2:], older.Items...) {
		if item.Thread != fmt.Sprintf("thread_%02d", InspectionLimit+2-i) || item.Access != "participant_admin" {
			t.Fatal("wrong inspection", i, item)
		}
	}
	access := query(p, viewers, nil)
	if !access.Viewers || len(access.Items) != 4 || access.Items[3].Action != "viewers" || access.Items[0].Action != "log" || access.Items[0].Thread != "" {
		t.Fatal(access)
	}
	again := query(p, empty, nil)
	if again.Items[0].Access != "admin" || again.Items[0].Thread != "newer" {
		t.Fatal(again.Items[0])
	}
}

func TestInspectionRecordScope(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	other := seed(t, s)
	var unrelated, nonprivate, valid, foreign string
	mark := func(pr Principal, script func(*Tx)) {
		t.Helper()
		mustWrite(t, s, pr, func(tx *Tx) error { script(tx); return tx.failure })
	}
	const note = "Only a logged review should see this"
	id := func(tx *Tx) string { return fmt.Sprint(tx.Head()) }
	mark(p, func(tx *Tx) {
		tx.record(Event{Private: true, Kind: "incident.reported", Detail: note})
		unrelated = id(tx)
		tx.record(Event{Kind: "private.log_read", Detail: note})
		nonprivate = id(tx)
		tx.record(Event{Kind: "private.log_read", Private: true, Detail: note})
		valid = id(tx)
	})
	mark(other, func(tx *Tx) {
		for range 12 {
			tx.record(Event{Kind: "private.log_read", Private: true, Detail: "Other workspace marker"})
		}
		foreign = id(tx)
	})
	query := func(pr Principal, record, purpose string, want error) {
		t.Helper()
		var got InspectionRecord
		err := s.Write(t.Context(), pr, func(tx *Tx) error {
			var err error
			got, err = tx.InspectionRecord(InspectionRecordQuery{Record: record, Purpose: purpose})
			return err
		})
		if !errors.Is(err, want) {
			t.Fatalf("inspection record error %v, want %v", err, want)
		}
		if want != nil {
			if got != (InspectionRecord{}) {
				t.Fatal("failed query returned a record")
			}
		} else if got.Entry.Detail != note || got.Record != valid || got.Entry.Seq <= 0 || got.Entry.Kind != "private.log_read" {
			t.Fatal("wrong workspace receipt")
		}
	}
	for _, user := range []string{"sam", "zoe", "bot"} {
		query(Principal{p.Scope, user}, valid, "inspect", ErrDenied)
	}
	query(p, valid, "  ", ErrInvalid)
	query(p, valid, strings.Repeat("x", 181), ErrInvalid)
	query(p, "", "inspect", ErrInvalid)
	for _, record := range []string{unrelated, nonprivate, foreign} {
		query(p, record, "inspect", ErrMissing)
	}
	query(p, valid, "inspect", nil)
	if err := s.View(t.Context(), p, func(tx *Tx) error {
		var count int
		for _, e := range tx.Events("", 0, 100) {
			if e.Kind == "private.log_read" && e.Inspection != nil && e.Inspection.Action == "receipt" {
				if e.Subject != valid || e.Detail != "inspect" || !e.Private {
					t.Fatal("wrong access reason")
				}
				count++
			}
		}
		if count != 1 {
			t.Fatalf("%d receipt reads", count)
		}
		return tx.failure
	}); err != nil {
		t.Fatal(err)
	}
}
