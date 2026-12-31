package core

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

// Check the projection against an actual authorized read, including the
// instant a grant expires and overlapping administrator/member paths.
func TestThreadReaders(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	other := seed(t, s)
	if err := s.Provision(t.Context(), p.Scope, Workspace{ID: p.Space, Budget: 100, MaxWorkers: 10}, []Member{{ID: "second", Name: "Second", Role: "admin"}}); err != nil {
		t.Fatal(err)
	}
	when := time.Date(2031, 1, 1, 12, 0, 0, 0, time.UTC)
	var id, grant string
	mustWrite(t, s, p, func(tx *Tx) error {
		tx.Now = when
		r, err := tx.CreateThread(NewThread{Title: "private-name", Private: true, Members: []string{"sam", "zoe"}})
		if err != nil {
			return err
		}
		id = r.ID
		if _, err := tx.Post(id, NewPost{Text: "private-body", Intent: "finding"}); err != nil {
			return err
		}
		g, err := tx.GrantReview(id, "zoe", "C-17")
		grant = g.ID
		return err
	})
	read := func(who Principal, purpose string, at time.Time) (ThreadAccess, error) {
		var answer ThreadAccess
		err := s.Write(t.Context(), who, func(tx *Tx) error {
			tx.Now = at
			var e error
			answer, e = tx.ThreadReaders(ReaderQuery{id, purpose})
			return e
		})
		return answer, err
	}
	for _, u := range []string{"sam", "zoe", "bot"} {
		if r, err := read(Principal{p.Scope, u}, "reason", when); !errors.Is(err, ErrDenied) || len(r.Readers) > 0 {
			t.Fatal(u, r, err)
		}
	}
	if r, err := read(other, "reason", when); !errors.Is(err, ErrMissing) || len(r.Readers) > 0 {
		t.Fatal(r, err)
	}
	if _, err := read(Principal{p.Scope, "second"}, "", when); !errors.Is(err, ErrMissing) {
		t.Fatal("unlogged inspection", err)
	}
	if _, err := read(p, strings.Repeat("x", 181), when); !errors.Is(err, ErrInvalid) {
		t.Fatal("unbounded purpose", err)
	}
	check := func(at time.Time, want int) ThreadAccess {
		t.Helper()
		r, err := read(Principal{p.Scope, "second"}, "review overlapping access", at)
		if err != nil || r.Thread != id || !r.AsOf.Equal(at) || len(r.Readers) != want {
			t.Fatal(r, err)
		}
		raw, _ := json.Marshal(r)
		if strings.Contains(string(raw), "private-") {
			t.Fatal("thread contents in scope review")
		}
		for _, user := range []string{"alex", "second", "bot", "zoe", "sam"} {
			var actual bool
			err := s.Write(t.Context(), Principal{p.Scope, user}, func(tx *Tx) error {
				tx.Now = at
				var th Thread
				actual = tx.get("threads", id, &th) && tx.access(th, "independent check")
				return tx.failure
			})
			if err != nil && !errors.Is(err, ErrDenied) {
				t.Fatal(user, err)
			}
			listed := slices.ContainsFunc(r.Readers, func(a ThreadReader) bool { return a.ID == user })
			if actual != listed {
				t.Fatal("wrong reader", user, r, actual, err)
			}
		}
		return r
	}
	start := check(when, 4)
	if start.NextExpiry == nil || !start.NextExpiry.Equal(when.Add(time.Hour)) {
		t.Fatal(start)
	}
	for _, a := range start.Readers {
		switch a.ID {
		case "zoe":
			if !a.Participant || a.Administrator || len(a.Reviews) != 1 || a.Reviews[0].ID != grant {
				t.Fatal(a)
			}
		case "alex":
			if !a.Administrator || !a.Participant {
				t.Fatal(a)
			}
		case "second":
			if a.Participant || !a.Administrator {
				t.Fatal(a)
			}
		}
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		_, err := tx.Restrict(id, "zoe", start.Revision)
		return err
	})
	before := check(when.Add(time.Hour-time.Microsecond), 4)
	for _, a := range before.Readers {
		if a.ID == "zoe" && (a.Participant || len(a.Reviews) != 1) {
			t.Fatal(a)
		}
	}
	if r := check(when.Add(time.Hour), 3); r.NextExpiry != nil {
		t.Fatal("expired review shown")
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		tx.Now = when.Add(2 * time.Hour)
		g, err := tx.GrantReview(id, "zoe", "C-18")
		if err != nil {
			return err
		}
		_, err = tx.RevokeReview(g.ID, "finished")
		if err != nil {
			return err
		}
		sam, ok := tx.member("sam")
		if !ok {
			t.Fatal("missing participant")
		}
		sam.Suspended = true
		tx.save("members", sam.ID, sam)
		return tx.failure
	})
	check(when.Add(2*time.Hour+time.Second), 2)
	if err := s.View(t.Context(), p, func(tx *Tx) error {
		if !slices.ContainsFunc(tx.LatestEvents(100), func(e Event) bool {
			return e.Kind == "private.readers_reviewed" && e.Private && e.Subject == id && e.Actor == "second"
		}) {
			t.Fatal("missing admin audit")
		}
		return tx.failure
	}); err != nil {
		t.Fatal(err)
	}
}
