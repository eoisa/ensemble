package core

import (
	"errors"
	"testing"
	"time"
)

// A reviewer can have two independent sources of access. Dropping
// membership must take away moderation even before a grant expires.
func TestPrivateReviewReadOnly(t *testing.T) {
	s := database(t)
	admin := seed(t, s)
	owner := Principal{admin.Scope, "sam"}
	reviewer := Principal{admin.Scope, "zoe"}
	var topic, source, incident string
	mustWrite(t, s, owner, func(tx *Tx) error {
		r, err := tx.CreateThread(NewThread{Title: "Restricted evidence", Private: true, Members: []string{reviewer.User}})
		if err != nil {
			return err
		}
		topic = r.ID
		r, err = tx.Post(topic, NewPost{Text: "Check the sample size", Intent: "finding"})
		if err != nil {
			return err
		}
		source = r.ID
		_, err = tx.Report(source, "accuracy")
		return err
	})
	mustWrite(t, s, admin, func(tx *Tx) error {
		incident = tx.Incidents()[0].ID
		_, err := tx.GrantReview(topic, reviewer.User, incident)
		return err
	})
	mustWrite(t, s, reviewer, func(tx *Tx) error {
		a := tx.Incidents()
		if len(a) != 1 || a[0].AccessUntil != nil {
			t.Fatal("direct membership", a)
		}
		if _, err := tx.Resolve(incident, "Evidence checked against aggregate"); err != nil {
			return err
		}
		_, err := tx.Report(source, "privacy")
		return err
	})
	mustWrite(t, s, owner, func(tx *Tx) error {
		_, err := tx.Restrict(topic, reviewer.User, 1)
		return err
	})
	mustWrite(t, s, reviewer, func(tx *Tx) error {
		a, err := tx.Cases("open", "")
		if err != nil || len(a.Items) != 1 || a.Items[0].AccessUntil == nil {
			t.Fatal("temporary scope", a, err)
		}
		open := a.Items[0].ID
		if _, err := tx.InspectIncident(open); err != nil {
			return err
		}
		if _, err := tx.InspectImpact(open, ""); err != nil {
			return err
		}
		if _, err := tx.Hold(source, "Lost direct access"); !errors.Is(err, ErrDenied) {
			t.Fatal("withdrawal", err)
		}
		if _, err := tx.Resolve(open, "Lost direct access"); !errors.Is(err, ErrDenied) {
			t.Fatal("resolution", err)
		}
		if _, err := tx.Post(topic, NewPost{Text: "After removal", Intent: "result"}); !errors.Is(err, ErrMissing) {
			t.Fatal("write", err)
		}
		if _, err := tx.Report(source, "identity"); err != nil {
			return err
		}
		tx.Now = tx.Now.Add(time.Hour)
		if _, err := tx.Hold(source, "Expired inspection"); !errors.Is(err, ErrMissing) {
			t.Fatal("expired withdrawal", err)
		}
		if _, err := tx.Resolve(open, "Expired inspection"); !errors.Is(err, ErrMissing) {
			t.Fatal("expired resolution", err)
		}
		if _, err := tx.Report(source, "identity"); !errors.Is(err, ErrMissing) {
			t.Fatal("expired report", err)
		}
		return nil
	})
	mustWrite(t, s, admin, func(tx *Tx) error {
		a, err := tx.Cases("open", "")
		if err != nil || len(a.Items) != 2 {
			t.Fatal("did not preserve independent warning", a, err)
		}
		if _, err := tx.Hold(source, "Authorized withdrawal"); err != nil {
			return err
		}
		for _, i := range a.Items {
			if _, err := tx.Resolve(i.ID, "Administrative action"); err != nil {
				return err
			}
		}
		inspected := 0
		for _, ev := range tx.Events("", 0, 100) {
			if ev.Actor == admin.User && ev.Subject == topic && ev.Kind == "private.inspected" && ev.Detail != "" {
				inspected++
			}
		}
		if inspected < 3 {
			t.Fatalf("expected logged administrator reads for three actions, got %d", inspected)
		}
		return nil
	})
}

func TestRestrictedServiceBoundary(t *testing.T) {
	s := database(t)
	admin := seed(t, s)
	bot := Principal{admin.Scope, "bot"}
	var hidden, post, public string
	var head, board int64
	mustWrite(t, s, bot, func(tx *Tx) error {
		if _, err := tx.CreateThread(NewThread{Title: "Service only", Private: true}); !errors.Is(err, ErrDenied) {
			t.Fatal("service opened private thread", err)
		}
		r, err := tx.CreateThread(NewThread{Title: "Open"})
		if err != nil {
			return err
		}
		public = r.ID
		if _, err = tx.Post(public, NewPost{Text: "Deployment health", Intent: "finding"}); err != nil {
			return err
		}
		head, board = tx.Head(), tx.BoardHead()
		return nil
	})
	mustWrite(t, s, admin, func(tx *Tx) error {
		if _, err := tx.CreateThread(NewThread{Title: "Restricted", Private: true, Members: []string{bot.User}}); !errors.Is(err, ErrMissing) {
			t.Fatal("service invited", err)
		}
		r, err := tx.CreateThread(NewThread{Title: "Private label", Private: true})
		if err != nil {
			return err
		}
		hidden = r.ID
		// Reproduce a legacy row listing a service as both owner and member.
		var old Thread
		if !tx.get("threads", hidden, &old) {
			return ErrMissing
		}
		old.Members = append(old.Members, bot.User)
		old.Owner = bot.User
		tx.save("threads", hidden, old)
		r, err = tx.Post(hidden, NewPost{Text: "private marker", Intent: "finding"})
		post = r.ID
		return err
	})
	mustWrite(t, s, bot, func(tx *Tx) error {
		if head != tx.Head() || board != tx.BoardHead() {
			t.Fatal("private activity visible via invalidation")
		}
		page, err := tx.Forum(ForumQuery{})
		if err != nil || len(page.Topics) != 1 || page.Discussion == nil || page.Discussion.Thread.ID != public {
			t.Fatal("public forum", page, err)
		}
		page, err = tx.Forum(ForumQuery{Thread: hidden, Purpose: "Internal", Search: "private"})
		if err != nil || len(page.Topics) != 0 || page.Discussion != nil {
			t.Fatal("search or deep link", page, err)
		}
		if _, err = tx.Forum(ForumQuery{After: hidden}); !errors.Is(err, ErrMissing) {
			t.Fatal("cursor", err)
		}
		if _, err = tx.Post(hidden, NewPost{Text: "write", Intent: "proposal"}); !errors.Is(err, ErrMissing) {
			t.Fatal("post", err)
		}
		if _, err = tx.Report(post, "identity"); !errors.Is(err, ErrMissing) {
			t.Fatal("report", err)
		}
		if _, err = tx.Claim(ClaimQuery{Post: post}); !errors.Is(err, ErrMissing) {
			t.Fatal("claim", err)
		}
		if _, err = tx.Restrict(hidden, admin.User, 1); !errors.Is(err, ErrMissing) {
			t.Fatal("former owner", err)
		}
		return nil
	})
}
