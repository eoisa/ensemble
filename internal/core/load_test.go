package core

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"testing"
	"time"
)

func TestLedgerRollingOracle(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	other := seed(t, s)
	id := makeMission(t, s, p, 10000, false)
	fixed := time.Date(2026, 1, 1, 7, 10, 5, 0, time.UTC)
	rand := rand.New(rand.NewPCG(231, 781))
	expenses := []Expense{}
	mustWrite(t, s, p, func(tx *Tx) error {
		for i := range 160 {
			account := "primary"
			if i%7 == 3 {
				account = "independent"
			}
			key := ID("test")
			at := fixed.Add(time.Duration(rand.IntN(96000000)-84000000) * time.Microsecond)
			if i < 9 {
				at = fixed.Add(-time.Minute).Add(time.Duration(i-4) * time.Microsecond)
			}
			e := Expense{ID: key, Mission: id, Task: ID("task"), Attempt: key, Provider: "test", Account: account, At: at, State: "held", Tokens: rand.IntN(20000) + 1}
			tx.save("expenses", e.ID, e, id)
			if i%4 == 0 {
				e.State = "unknown"
			} else if i%4 == 1 {
				e.State = "settled"
			}
			tx.save("expenses", e.ID, e, id)
			expenses = append(expenses, e)
		}
		for i := range 200 {
			tx.Now = fixed.Add(time.Duration(rand.IntN(100000000)-20000000) * time.Microsecond)
			if i < 9 {
				tx.Now = fixed.Add(time.Duration(i-4) * time.Microsecond)
			}
			if i == 10 || i == 11 {
				tx.Now = fixed.Add(2 * time.Minute)
			}
			key := "primary"
			if i%2 == 1 {
				key = "independent"
			}
			active, requests, tokens := 0, 0, 0
			for _, e := range expenses {
				if e.Account != key {
					continue
				}
				if e.State != "settled" {
					active++
				}
				if e.At.After(tx.Now.Add(-time.Minute)) {
					requests++
					tokens += e.Tokens
				}
			}
			q := Quote{Account: key, RequestsPerMinute: requests + 1, Tokens: 174, TokensPerMinute: tokens + 174, Concurrent: active + 1}
			if !tx.withinRate(q) {
				return fmt.Errorf("legal request refused at %s, %+v", tx.Now, q)
			}
			for _, field := range []string{"rate", "tokens", "slots"} {
				limit := q
				switch field {
				case "rate":
					limit.RequestsPerMinute--
				case "tokens":
					limit.TokensPerMinute--
				case "slots":
					limit.Concurrent--
				}
				if tx.withinRate(limit) {
					t.Fatalf("exceeded %s at %s", field, tx.Now)
				}
			}
		}
		return nil
	})
	mustWrite(t, s, other, func(tx *Tx) error {
		tx.Now = fixed
		if !tx.withinRate(Quote{Account: "primary", RequestsPerMinute: 1, Tokens: 100, TokensPerMinute: 100, Concurrent: 1}) {
			t.Fatal("quota crossed customer boundary")
		}
		return nil
	})
	if err := s.Write(t.Context(), p, func(tx *Tx) error {
		tx.exec(`UPDATE ensemble.expenses SET data=jsonb_set(data,'{tokens}','0') WHERE id=$1`, expenses[0].ID)
		return nil
	}); err == nil {
		t.Fatal("reservation could be rewritten")
	}
}

func TestCountersStayWithState(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := makeMission(t, s, p, 1000, false)
	check := func() {
		t.Helper()
		if err := s.View(t.Context(), p, func(tx *Tx) error {
			var valid bool
			tx.read(`WITH actual AS (
        SELECT mission,(data->>'revision')::int AS revision,count(*) AS total,
         count(*) FILTER(WHERE data->>'state'='running') AS leased,
         count(*) FILTER(WHERE data->>'state'='ready') AS ready,
         count(*) FILTER(WHERE data->>'state'='accepted') AS accepted
         FROM ensemble.tasks GROUP BY 1,2
       )
       SELECT NOT EXISTS(SELECT 1 FROM actual a FULL JOIN ensemble.task_counts c USING(mission,revision)
        WHERE (a.total,a.leased,a.ready,a.accepted) IS DISTINCT FROM (c.total,c.leased,c.ready,c.accepted))`, &valid)
			if !valid {
				return errors.New("task count mismatch")
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	check()
	lead := take(t, s, p, 1)
	check()
	if err := s.Renew(t.Context(), lead); err != nil {
		t.Fatal(err)
	}
	check()
	complete(t, s, lead, Action{Kind: "fork", Team: []Assignment{{"a", "analyst", "Read a"}, {"b", "analyst", "Read b"}}}, 1)
	check()
	a, b := take(t, s, p, 1), take(t, s, p, 1)
	check()
	complete(t, s, a, Action{Kind: "report", Text: "Result one"}, 1)
	check()
	runCommand(t, s, p, id, Control{Action: "pause"})
	check()
	if err := s.Complete(t.Context(), b, Outcome{Charge: 1}); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	check()
	runCommand(t, s, p, id, Control{Action: "steer", Text: "A different investigation"})
	check()
	runCommand(t, s, p, id, Control{Action: "stop"})
	check()
}
