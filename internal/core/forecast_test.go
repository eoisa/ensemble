package core

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func readForecast(t *testing.T, s *Store, p Principal, id string) Forecast {
	t.Helper()
	var f Forecast
	if err := s.View(t.Context(), p, func(tx *Tx) error {
		m, err := tx.Mission(id)
		if err != nil {
			return err
		}
		f, err = tx.Forecast(m)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestForecastMatchesSharedPool(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		requests, tokens, active int
		budget                   int64
		fit, rate, spend         int
	}{
		{"requests", 3, 1000, 4, 500, 2, 2, 0},
		{"tokens", 10, 59, 4, 500, 1, 3, 0},
		{"concurrency", 10, 1000, 3, 500, 3, 1, 0},
		{"funds", 10, 1000, 4, 105, 2, 0, 2},
		{"first turn blocks", 10, 1000, 4, 51, 0, 0, 4},
		{"full", 10, 1000, 4, 205, 4, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := deployment()
			q := Quote{Account: "private-customer-id", Provider: "test/model", MaxCost: 50, Tokens: 20, RequestsPerMinute: tc.requests, TokensPerMinute: tc.tokens, Concurrent: tc.active}
			d.Prices = map[string]Quote{"lead": q, "analyst": q, "researcher": q, "builder": q}
			s := install(t, database(t), d, false)
			p := Principal{d.Scope, "admin"}
			var id string
			mustWrite(t, s, p, func(tx *Tx) error {
				r, err := tx.Create(NewMission{Mode: Connected, Binding: d.Binding, Goal: "Compare source records", Deliverable: "report", Budget: tc.budget})
				id = r.ID
				return err
			})
			price := func(_ Scope, _ Mission, x Task) (Quote, error) { return d.Prices[x.Role], nil }
			lead, err := s.Claim(t.Context(), p.Scope, price)
			if err != nil {
				t.Fatal(err)
			}
			complete(t, s, lead, Action{Kind: "fork", Team: []Assignment{{"a", "analyst", "Read one"}, {"b", "analyst", "Read two"}, {"c", "researcher", "Read three"}, {"d", "researcher", "Read four"}}}, 5)
			before := inspect(t, s, p, id)
			f := readForecast(t, s, Principal{d.Scope, "security"}, id)
			if f.Free != 16 || f.Ready != 4 || f.Considered != 4 || f.Fits != tc.fit || f.BudgetLimited != tc.spend || f.RateLimited != tc.rate || f.Unpriced != 0 || f.Available != tc.budget-5 || f.WorkspaceRemaining != d.Policy.Budget-5 || f.MaxTurn != 50 || f.Reserve != int64(tc.fit)*50 || len(f.Routes) != 3 {
				t.Fatalf("preview %+v", f)
			}
			for _, r := range f.Routes {
				if r.Pool != 1 || r.RequestsLeft != int64(tc.requests-1) || r.TokensLeft != int64(tc.tokens-20) || r.ConcurrentLeft != int64(tc.active) || r.Role == "builder" {
					t.Fatal(r)
				}
			}
			encoded, _ := json.Marshal(f)
			if strings.Contains(string(encoded), q.Account) {
				t.Fatal("exposed billing pool")
			}
			if !reflect.DeepEqual(before, inspect(t, s, p, id)) {
				t.Fatal("forecast mutated mission")
			}
			jobs, err := s.ClaimBatch(t.Context(), p.Scope, price, MaxBatch)
			if tc.fit == 0 && !errors.Is(err, ErrIdle) || tc.fit > 0 && err != nil || len(jobs) != tc.fit {
				t.Fatalf("jobs %d, err %v", len(jobs), err)
			}
			after := readForecast(t, s, p, id)
			if after.Leased != tc.fit || after.Available != f.Available-f.Reserve || after.Routes[0].ConcurrentLeft != int64(tc.active-tc.fit) {
				t.Fatalf("after admission %+v", after)
			}
			if len(jobs) > 0 {
				if err = s.Complete(t.Context(), jobs[0], Outcome{Uncertain: true}); err != nil {
					t.Fatal(err)
				}
				paused := readForecast(t, s, p, id)
				if paused.State != "paused" || paused.Leased != 0 || paused.Available != after.Available || paused.Routes[0].ConcurrentLeft != after.Routes[0].ConcurrentLeft {
					t.Fatalf("uncertain calls lost: %+v", paused)
				}
			}
		})
	}
}

func TestDecisionBindsForecast(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := makeMission(t, s, p, 199, false)
	var ids []string
	mustWrite(t, s, p, func(tx *Tx) error {
		for _, c := range []Control{{Action: "budget", Revision: 1, Generation: 1, Proposed: 500, Text: "Research costs"}, {Action: "scale", Revision: 1, Generation: 1, Proposed: 100, Text: "Parallel checks"}} {
			r, err := tx.CommandMission(id, c)
			if err != nil {
				return err
			}
			ids = append(ids, r.ID)
		}
		return nil
	})
	var budget, scale Decision
	for _, d := range inspect(t, s, p, id).Decisions {
		if d.ID == ids[0] {
			budget = d
		} else if d.ID == ids[1] {
			scale = d
		}
	}
	if budget.Forecast == nil || scale.Forecast == nil || budget.Forecast.Budget != 500 || scale.Forecast.Slots != 100 || scale.Forecast.Budget != 199 || scale.Forecast.Fits != 1 || scale.Forecast.Reserve != 0 {
		t.Fatal(budget, scale)
	}
	// Simulate corruption. The response still carries the original digest.
	err := s.Write(t.Context(), p, func(tx *Tx) error {
		tampered := budget
		f := *budget.Forecast
		f.Reserve = 1
		tampered.Forecast = &f
		tx.save("decisions", tampered.ID, tampered, id)
		_, err := tx.Respond(budget.ID, Response{Accept: true, Digest: budget.Digest})
		return err
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatal("accepted altered forecast", err)
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		_, err := tx.Respond(scale.ID, Response{Accept: true, Digest: scale.Digest})
		return err
	})
	after := inspect(t, s, p, id)
	if after.Mission.Slots != 100 || after.Mission.Budget != 199 {
		t.Fatal(after.Mission)
	}
	for _, d := range after.Decisions {
		if d.ID == budget.ID && d.State != "superseded" || d.ID == scale.ID && d.State != "approved" {
			t.Fatal(d)
		}
	}
}
