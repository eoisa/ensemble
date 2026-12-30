package core

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func limitFixture(t *testing.T, db *Store) (*Store, Principal, Deployment, Pricing) {
	t.Helper()
	d := deployment()
	q := Quote{Account: "pool-a-hidden", Provider: "openai/approved", MaxCost: 50, RequestsPerMinute: 100, TokensPerMinute: 10000, Tokens: 32, Concurrent: 20}
	d.Prices = map[string]Quote{"lead": q, "researcher": q}
	q.Account = "pool-b-hidden"
	q.Provider = "anthropic/approved"
	d.Prices["analyst"] = q
	s := install(t, db, d, false)
	price := func(_ Scope, _ Mission, x Task) (Quote, error) { return d.Prices[x.Role], nil }
	return s, Principal{d.Scope, "admin"}, d, price
}
func limitedRun(t *testing.T, s *Store, p Principal, d Deployment) string {
	t.Helper()
	var id string
	mustWrite(t, s, p, func(tx *Tx) error {
		r, err := tx.Create(NewMission{Mode: Connected, Binding: d.Binding, Goal: "Compare source records", Deliverable: "report", Budget: 500})
		id = r.ID
		return err
	})
	return id
}
func readNotices(t *testing.T, s *Store, p Principal) []ProviderNotice {
	t.Helper()
	var n []ProviderNotice
	if err := s.View(t.Context(), p, func(tx *Tx) error { n = tx.ProviderNotices(); return tx.failure }); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(n)
	if strings.Contains(string(raw), "hidden") {
		t.Fatal("exposed billing pool")
	}
	return n
}
func billingRequest() *ModelRequest {
	const body = `{"model":"approved","input":"synthetic"}`
	return &ModelRequest{Bytes: len(body), Digest: Digest([]byte(body)), Forum: []PostRange{}}
}

func TestStartOnceAndAccountPause(t *testing.T) {
	db := database(t)
	s, p, d, price := limitFixture(t, db)
	ctx := t.Context()
	other, q, od, op := limitFixture(t, db)
	id := limitedRun(t, s, p, d)
	replica, err := db.Bind(ctx, []Deployment{d})
	if err != nil {
		t.Fatal(err)
	}
	lead, err := s.Claim(ctx, p.Scope, price)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CheckIn(ctx, []Job{lead}); !errors.Is(err, ErrInvalid) {
		t.Fatal("missing model request approved", err)
	}
	lead.Request = billingRequest()
	var starts atomic.Int32
	var wg sync.WaitGroup
	for i := range 16 {
		server := []*Store{s, replica}[i%2]
		wg.Go(func() {
			_, err := server.CheckIn(ctx, []Job{lead})
			if err == nil {
				starts.Add(1)
			} else if !errors.Is(err, ErrStale) {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if starts.Load() != 1 {
		t.Fatal("dispatch count", starts.Load())
	}
	if err = s.Renew(ctx, lead); err != nil {
		t.Fatal(err)
	}
	complete(t, s, lead, Action{Kind: "fork", Team: []Assignment{{"r1", "researcher", "First"}, {"r2", "researcher", "Second"}, {"r3", "researcher", "Third"}, {"independent", "analyst", "Unrelated provider"}}}, 5)
	jobs, err := s.ClaimBatch(ctx, p.Scope, price, 4)
	if err != nil || len(jobs) != 4 {
		t.Fatal(len(jobs), err)
	}
	for i := range jobs {
		jobs[i].Request = billingRequest()
	}
	// Bring together one pool's calls. The last job uses a different pool.
	slices.SortFunc(jobs, func(a, b Job) int { return strings.Compare(b.Task.Role, a.Task.Role) })
	if jobs[3].Task.Role != "analyst" {
		t.Fatal("wrong test setup")
	}
	if _, err = s.CheckIn(ctx, jobs[:2]); err != nil {
		t.Fatal(err)
	}
	retry := time.Now().UTC().Add(2 * time.Minute).Truncate(time.Second)
	if err = s.Complete(ctx, jobs[0], Outcome{Failure: "rate", Retryable: true, Throttle: &Throttle{Delay: 3 * time.Second, After: retry}}); err != nil {
		t.Fatal(err)
	}
	// Already dispatched must remain reserved. A second start during the
	// pause must not settle or abandon its real in-flight charge.
	if _, err = replica.CheckIn(ctx, jobs[1:2]); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	if err = s.Renew(ctx, jobs[1]); err != nil {
		t.Fatal("throttle broke active heartbeat", err)
	}
	if _, err = s.CheckIn(ctx, jobs[2:]); !errors.Is(err, ErrLimit) {
		t.Fatal("expected split", err)
	}
	if _, err = s.CheckIn(ctx, jobs[2:3]); !errors.Is(err, ErrLimit) {
		t.Fatal("unsent was authorized", err)
	}
	if _, err = replica.CheckIn(ctx, jobs[3:]); err != nil {
		t.Fatal("second pool stalled", err)
	}
	held := inspect(t, s, p, id)
	if held.Mission.Held != 100 || held.Mission.Spent != 5 || held.Counts.Leased != 2 || held.Mission.State != "running" {
		t.Fatal(held.Mission, held.Counts)
	}
	complete(t, replica, jobs[3], Action{Kind: "report", Text: "Analyst finished"}, 20)
	if err = replica.Complete(ctx, jobs[1], Outcome{Failure: "rate", Retryable: true, Throttle: &Throttle{Delay: 4 * time.Second}}); err != nil {
		t.Fatal(err)
	}
	notices := readNotices(t, replica, p)
	if len(notices) != 1 || !notices[0].Until.Equal(retry) || !slices.Equal(notices[0].Roles, []string{"lead", "researcher"}) || notices[0].Review != "" {
		t.Fatal("shortened or missing pause", notices)
	}
	if len(readNotices(t, s, Principal{d.Scope, "member"})) != 0 {
		t.Fatal("ordinary account received provider notices")
	}
	next := limitedRun(t, replica, p, d)
	f := readForecast(t, s, p, next)
	if f.Fits != 0 || f.RateLimited != 1 || f.Reserve != 0 {
		t.Fatal(f)
	}
	for _, r := range f.Routes {
		if (r.Role == "analyst") != (r.RetryAt == nil) || r.Review {
			t.Fatal(r)
		}
	}
	if _, err = replica.Claim(ctx, p.Scope, price); !errors.Is(err, ErrIdle) {
		t.Fatal("throttle bypassed on new mission", err)
	}
	if len(inspect(t, s, p, next).Expenses) != 0 {
		t.Fatal("paid reservation made during cooldown")
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		tx.Now = retry.Add(-time.Microsecond)
		if tx.withinRate(d.Prices["lead"]) {
			t.Fatal("early retry")
		}
		tx.Now = retry
		if !tx.withinRate(d.Prices["lead"]) {
			t.Fatal("no recovery at boundary")
		}
		return nil
	})
	limitedRun(t, other, q, od)
	if _, err = other.Claim(ctx, q.Scope, op); err != nil || len(readNotices(t, other, q)) != 0 {
		t.Fatal("pause crossed a workspace", err)
	}
}
func TestProviderReviewIsExplicitAndBound(t *testing.T) {
	s, p, d, price := limitFixture(t, database(t))
	ctx := t.Context()
	id := limitedRun(t, s, p, d)
	j, err := s.Claim(ctx, p.Scope, price)
	if err != nil {
		t.Fatal(err)
	}
	j.Request = billingRequest()
	if _, err = s.CheckIn(ctx, []Job{j}); err != nil {
		t.Fatal(err)
	}
	if err = s.Complete(ctx, j, Outcome{Failure: "billing", Throttle: &Throttle{Delay: time.Minute, Billing: true}}); err != nil {
		t.Fatal(err)
	}
	before := inspect(t, s, p, id)
	n := readNotices(t, s, p)
	if before.Mission.State != "blocked" || before.Mission.Held != 0 || len(n) != 1 || n[0].Review != "billing" {
		t.Fatal(before.Mission, n)
	}
	next := limitedRun(t, s, p, d)
	if _, err = s.Claim(ctx, p.Scope, price); !errors.Is(err, ErrIdle) {
		t.Fatal(err)
	}
	if after := inspect(t, s, p, next); after.Mission.State != "blocked" || len(after.Expenses) > 0 {
		t.Fatal("charged a blocked account", after.Mission)
	}
	clear := func(who, role, notice string) error {
		return s.Write(ctx, Principal{d.Scope, who}, func(tx *Tx) error {
			_, err := tx.ReviewProvider(ProviderReview{Role: role, Notice: notice, Reason: "Account capacity restored"})
			return err
		})
	}
	if !errors.Is(clear("security", "lead", n[0].Notice), ErrDenied) || !errors.Is(clear("admin", "analyst", n[0].Notice), ErrConflict) || !errors.Is(clear("admin", "lead", ID("notice")), ErrConflict) {
		t.Fatal("invalid review accepted")
	}
	if err = clear("admin", "researcher", n[0].Notice); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(clear("admin", "lead", n[0].Notice), ErrConflict) {
		t.Fatal("stale confirmation accepted")
	}
	after := readNotices(t, s, p)
	if len(after) != 1 || after[0].Review != "" || after[0].Notice == n[0].Notice || !after[0].Until.Equal(n[0].Until) {
		t.Fatal("review changed retry floor", after)
	}
	if inspect(t, s, p, id).Mission.State != "blocked" || inspect(t, s, p, next).Mission.State != "blocked" {
		t.Fatal("review caused an unrequested start")
	}
}
