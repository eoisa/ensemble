package core

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

// Separate an issued job, the selected excerpts in its authorized model
// request, a metered response and the downstream cost of that response.
func TestRequestAndInputDiffer(t *testing.T) {
	db := database(t)
	s, p, d, price := limitFixture(t, db)
	other := seed(t, db)
	ctx := t.Context()
	var source, reply, mission string
	const message = "💡 check every returned invitation independently"
	const follow = "Agreed. Check direct invitations too."
	mustWrite(t, s, p, func(tx *Tx) error {
		th, err := tx.CreateThread(NewThread{Title: "Case study"})
		if err != nil {
			return err
		}
		a, err := tx.Post(th.ID, NewPost{Intent: "finding", Text: message, AllowAgents: true})
		if err != nil {
			return err
		}
		source = a.ID
		b, err := tx.Post(th.ID, NewPost{Intent: "challenge", Text: follow, References: []string{source}, AllowAgents: true})
		if err != nil {
			return err
		}
		reply = b.ID
		// Restore eligibility before testing exact request byte ranges.
		if _, err = tx.AnswerChallenge(reply, Disposition{Claim: source, Outcome: "withdrawn", Reason: "I meant to add a separate check"}); err != nil {
			return err
		}
		m, err := tx.Create(NewMission{Mode: Connected, Binding: d.Binding, Goal: "Improve access", Budget: 500, Forum: true, Providers: []string{"openai", "anthropic"}})
		mission = m.ID
		return err
	})
	id := impactAlert(t, s, p, source)
	full := PostRange{ID: source, Total: len(message), Bytes: len(message)}
	clip := full
	clip.Bytes = 4
	descendant := PostRange{ID: reply, Total: len(follow), Bytes: len(follow)}
	variants := [][]PostRange{{clip}, {descendant}, {}, {full, descendant}}
	expected := []string{"direct", "descendant", "absent", "direct"}
	attempts := map[string]string{}
	var last Job
	for i, parts := range variants {
		j, err := s.Claim(ctx, p.Scope, price)
		if err != nil || len(j.Posts) != 2 {
			t.Fatal(err, len(j.Posts))
		}
		if i == 0 {
			for _, bad := range []*ModelRequest{
				nil, {Bytes: 30, Digest: "invalid", Forum: []PostRange{}},
				{Bytes: 0, Digest: Digest(nil), Forum: []PostRange{}},
				{Bytes: 30, Digest: Digest(nil), Forum: nil},
				{Bytes: 30, Digest: Digest(nil), Forum: []PostRange{{ID: source, Bytes: 2, Total: len(message)}}},
				{Bytes: 30, Digest: Digest(nil), Forum: []PostRange{{ID: source, Bytes: 4, Total: 3}}},
				{Bytes: 30, Digest: Digest(nil), Forum: []PostRange{{ID: ID("post"), Bytes: 4, Total: len(message)}}},
				{Bytes: 30, Digest: Digest(nil), Forum: []PostRange{clip, clip}},
				{Bytes: 8, Digest: Digest(nil), Forum: []PostRange{full}},
			} {
				j.Request = bad
				if _, err := s.CheckIn(ctx, []Job{j}); !errors.Is(err, ErrInvalid) {
					t.Fatal("invalid receipt admitted", err, bad)
				}
			}
			mustWrite(t, s, p, func(tx *Tx) error {
				var rows int
				tx.read("SELECT (SELECT count(*) FROM ensemble.model_starts)+(SELECT count(*) FROM ensemble.model_requests)", &rows)
				if rows != 0 {
					t.Fatal("orphaned reservation approval")
				}
				return nil
			})
		}
		j.Request = &ModelRequest{Bytes: 300, Digest: Digest([]byte(j.Task.Attempt)), Forum: parts}
		if _, err := s.CheckIn(ctx, []Job{j}); err != nil {
			t.Fatal("dispatch", err)
		}
		if _, err := s.CheckIn(ctx, []Job{j}); !errors.Is(err, ErrStale) {
			t.Fatal("second approval", err)
		}
		mustWrite(t, s, p, func(tx *Tx) error {
			e, err := tx.Inputs(j.Task.Attempt)
			if err != nil || e.Request == nil || e.Request.Digest != j.Request.Digest || e.Request.Bytes != 300 || !slices.Equal(e.Request.Forum, parts) || len(e.Direct) != 2 {
				t.Fatal("bad projection", e.Request, err)
			}
			b, err := json.Marshal(e)
			if err != nil || strings.Contains(string(b), "invitation") {
				t.Fatal("prompt text persisted")
			}
			return nil
		})
		attempts[j.Task.Attempt] = expected[i]
		last = j
		if i < len(variants)-1 {
			if err := s.Complete(ctx, j, Outcome{Action: Action{Kind: "note", Text: "Goal remains unchanged"}, Input: 60, Output: 4, Reference: ID("reply"), Charge: 4}); err != nil {
				t.Fatal(err)
			}
		}
	}
	// The four authorized requests include an empty list and a pending
	// transfer. References to the same post on later turns count as repeats.
	mustWrite(t, s, p, func(tx *Tx) error {
		m, err := tx.Mission(mission)
		if err != nil {
			return err
		}
		got, err := tx.ForumTraffic(m)
		want := ForumCounts{Requests: 4, WithForum: 3, Tasks: 1, Posts: 2, Selections: 4, Clipped: 1, Repeated: 2, Bytes: int64(4 + len(message) + 2*len(follow))}
		if err != nil || got.Total != want || got.Mission != m.ID || got.Revision != 1 || len(got.Routes) != 1 {
			t.Fatalf("forum receipt summary: %+v %v", got, err)
		}
		want.Provider = "openai"
		want.Role = "lead"
		if got.Routes[0] != want {
			t.Fatalf("route: %+v", got.Routes[0])
		}
		data, _ := json.Marshal(got)
		for _, marker := range []string{"invitation", source, reply, last.Task.ID, last.Task.Attempt, "pool-a-hidden", "approved"} {
			if strings.Contains(string(data), marker) {
				t.Fatal("forum source disclosed")
			}
		}
		tx.Actor.Role = "member"
		if _, err := tx.ForumTraffic(m); !errors.Is(err, ErrDenied) {
			t.Fatal("member saw aggregate", err)
		}
		tx.Actor.Role = "security"
		if audit, err := tx.ForumTraffic(m); err != nil || audit.Total != got.Total {
			t.Fatal("security mismatch", err)
		}
		// A new revision cannot pick up the old approved requests.
		m.Revision++
		empty, err := tx.ForumTraffic(m)
		if err != nil || empty.Total != (ForumCounts{}) || len(empty.Routes) != 0 {
			t.Fatal("carried traffic to a new revision", empty, err)
		}
		return nil
	})
	mustWrite(t, db, other, func(tx *Tx) error {
		var n int
		tx.read("SELECT count(*) FROM ensemble.model_requests", &n)
		if n != 0 {
			t.Fatal("cross tenant receipt")
		}
		return nil
	})
	if err := s.Write(ctx, p, func(tx *Tx) error {
		tx.exec("UPDATE ensemble.model_requests SET data='{}'::jsonb")
		return tx.failure
	}); err == nil {
		t.Fatal("mutable request record")
	}
	check := func(tx *Tx) error {
		rows, err := tx.ImpactDeliveries(id, mission, 1, "")
		if err != nil {
			return err
		}
		if rows.Total != 4 || rows.Direct != 4 || rows.Requests != 4 || rows.SourceRequests != 2 || rows.LinkedRequests != 1 || rows.Usage != 3 || rows.Gates != 4 || rows.Charged != 12 || rows.Reserved != 50 {
			t.Fatalf("incorrect request count %+v", rows)
		}
		for _, row := range rows.Items {
			if attempts[row.Attempt] != row.Request || row.Usage == (row.Attempt == last.Task.Attempt) {
				t.Fatal("bad status", row)
			}
		}
		return nil
	}
	mustWrite(t, s, p, check)
	if err := s.Complete(ctx, last, Outcome{Uncertain: true}); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		if _, err := tx.Hold(source, "Withdraw"); err != nil {
			return err
		}
		if _, err := tx.Inputs(last.Task.Attempt); !errors.Is(err, ErrMissing) {
			t.Fatal("held request details visible")
		}
		m, err := tx.Mission(mission)
		if err != nil {
			return err
		}
		if _, err := tx.ForumTraffic(m); !errors.Is(err, ErrMissing) {
			t.Fatal("held forum counts visible", err)
		}
		return check(tx)
	})
}

func TestAtomicRequestBatch(t *testing.T) {
	s, p, d, price := limitFixture(t, database(t))
	ctx := t.Context()
	limitedRun(t, s, p, d)
	j, err := s.Claim(ctx, p.Scope, price)
	if err != nil {
		t.Fatal(err)
	}
	j.Request = billingRequest()
	if _, err = s.CheckIn(ctx, []Job{j}); err != nil {
		t.Fatal(err)
	}
	complete(t, s, j, Action{Kind: "fork", Team: []Assignment{{"A", "analyst", "Read"}, {"B", "researcher", "Review"}}}, 1)
	jobs, err := s.ClaimBatch(ctx, p.Scope, price, 2)
	if err != nil || len(jobs) != 2 {
		t.Fatal(err)
	}
	jobs[0].Request = billingRequest()
	if _, err = s.CheckIn(ctx, jobs); !errors.Is(err, ErrInvalid) {
		t.Fatal("missing second receipt", err)
	}
	jobs[1].Request = billingRequest()
	if _, err = s.CheckIn(ctx, jobs); err != nil {
		t.Fatal("group not rolled back", err)
	}
	if err = s.RenewBatch(ctx, jobs); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		var n int
		tx.read(`SELECT count(*) FROM ensemble.model_requests r JOIN ensemble.model_starts s ON r.id=s.attempt`, &n)
		if n != 3 {
			t.Fatal("unexpected starts", n)
		}
		return nil
	})
}
