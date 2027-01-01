package core

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func TestApplicationTurnAccounting(t *testing.T) {
	if !(Expense{Provider: "application/reviewer", Account: applicationAccount}).applicationTurn() {
		t.Fatal("expected a host-billed reviewer")
	}
	for _, expense := range []Expense{
		{Provider: "application/reviewer", Account: applicationAccount, Reserved: 1},
		{Provider: "application/reviewer", Account: "other"},
		{Provider: "application/verifier", Account: applicationAccount},
		{Provider: "anthropic/reviewer", Account: applicationAccount},
		{Provider: "openai/lead", Account: applicationAccount},
	} {
		if expense.applicationTurn() {
			t.Fatalf("misclassified workspace receipt: %+v", expense)
		}
	}
}

func TestAccountUsage(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	other := seed(t, s)
	id := forkMany(t, s, p, 500, "researcher", "analyst")
	price := func(Scope, Mission, Task) (Quote, error) {
		return Quote{Provider: "openai/one", Account: Digest([]byte("pool")), Tokens: 100, RequestsPerMinute: 20, TokensPerMinute: 5000, Concurrent: 2, MaxCost: 40}, nil
	}
	jobs, err := s.ClaimBatch(t.Context(), p.Scope, price, 2)
	if err != nil || len(jobs) != 2 {
		t.Fatal(err, len(jobs))
	}
	var report UsageReport
	read := func(who Principal) error {
		return s.View(t.Context(), who, func(tx *Tx) error {
			m, err := tx.Mission(id)
			if err != nil {
				return err
			}
			report, err = tx.AccountUsage(m)
			return err
		})
	}
	for _, name := range []string{"sam", "zoe", "bot"} {
		if err := read(Principal{p.Scope, name}); !errors.Is(err, ErrDenied) {
			t.Fatal(name, err)
		}
	}
	if err := read(other); !errors.Is(err, ErrMissing) {
		t.Fatal(err)
	}
	if err := read(p); err != nil || report.Comparable() || report.Unpriced != 1 || len(report.Accounts) != 1 || report.Accounts[0].Held != 2 || report.Held != 80 {
		t.Fatal(report, err)
	}
	if err := s.Complete(t.Context(), jobs[0], Outcome{Input: 12, Output: 4, Reference: "response", Charge: 6, Failure: "retry", Retryable: true}); err != nil {
		t.Fatal(err)
	}
	runCommand(t, s, p, id, Control{Action: "pause"})
	if err := read(p); err != nil || report.Comparable() || report.Spent != 6 || report.Held != 40 || report.Accounts[0].Unknown != 1 || report.Accounts[0].Input != 12 {
		t.Fatal(report, err)
	}
	previous := report.Ledger
	mustWrite(t, s, p, func(tx *Tx) error {
		_, err := tx.ReconcileExpense(jobs[1].Task.Attempt, "operator_private_note")
		return err
	})
	if err := read(p); err != nil || report.Comparable() || report.Spent != 46 || report.Held != 0 || report.Accounts[0].UnverifiedMicros != 40 || report.Accounts[0].Unverified != 1 || report.Ledger == previous {
		t.Fatal(report, err)
	}
	raw, _ := json.Marshal(report)
	if strings.Contains(string(raw), "operator_private") || strings.Contains(string(raw), "response") {
		t.Fatal("exposed raw reference")
	}
	previous = report.Ledger
	if err := read(p); err != nil || previous != report.Ledger {
		t.Fatal("unstable snapshot", err)
	}
}

func TestAccountUsageDuplicateAndTotals(t *testing.T) {
	m := Mission{ID: "one", State: "blocked", Spent: 6}
	u := newUsageLedger(Scope{"a", "b"}, m)
	row := Expense{ID: "a", Attempt: "a", Mission: "one", Account: Digest([]byte("a")), Provider: "anthropic/one", Input: 1, Tokens: 40, Reference: "same", State: "settled", Reserved: 6, Charged: 3, At: time.Now()}
	if err := u.add(row); err != nil {
		t.Fatal(err)
	}
	if _, err := u.finish(""); !errors.Is(err, ErrConflict) {
		t.Fatal("missing row", err)
	}
	row.Provider = "anthropic/two"
	row.ID, row.Attempt = "b", "b"
	row.At = row.At.Add(-time.Hour)
	if err := u.add(row); err != nil {
		t.Fatal(err)
	}
	r, err := u.finish("")
	if err != nil || r.Comparable() || r.Accounts[0].Receipts != 2 || r.Accounts[0].Repeated != 1 || !r.Accounts[0].First.Equal(row.At) {
		t.Fatal(r, err)
	}
	row.Charged = 0
	row.Input = 0
	if err := u.add(row); err != nil {
		t.Fatal(err)
	}
	r, err = u.finish("")
	if err != nil || r.Accounts[0].ZeroUsage != 1 {
		t.Fatal(r, err)
	}
	row.Charged = 6
	if !errors.Is(u.add(row), ErrConflict) {
		t.Fatal("overstatement")
	}
}

// Exercise the operator read over many pages without making provider calls.
func TestAccountUsageBurst(t *testing.T) {
	if os.Getenv("ENSEMBLE_SCALE_TEST") != "yes" {
		t.Skip("use make expense-drill")
	}
	const requests = 17500
	s := database(t)
	p := seed(t, s)
	id := makeMission(t, s, p, Micro, false)
	runCommand(t, s, p, id, Control{Action: "pause"})
	mustWrite(t, s, p, func(tx *Tx) error {
		m, err := tx.Mission(id)
		if err != nil {
			return err
		}
		for _, provider := range []string{"anthropic", "openai"} {
			e := Expense{Mission: id, State: "settled", Account: Digest([]byte(provider)), Provider: provider + "/model", Input: 800, Output: 30, Tokens: 2000, Charged: 7, Reserved: 50, At: tx.Now}
			tx.exec(`INSERT INTO ensemble.expenses(tenant,space,id,mission,data)
 SELECT $1,$2,'job_'||$5::text||i,$3,$4::jsonb||jsonb_build_object(
 'id','job_'||$5::text||i,'attempt','job_'||$5::text||i,'task','worker_'||i,
 'reference','receipt_'||i) FROM generate_series(1,$6::int) i`,
				p.Tenant, p.Space, id, e, provider, requests)
			m.Spent += requests * 7
			tx.Workspace.Spent += requests * 7
		}
		tx.putMission(&m)
		return tx.failure
	})
	verifyResponseReadPlan(t, s, p)
	var digest string
	for round := range 2 {
		start := time.Now()
		var r UsageReport
		err := s.View(t.Context(), p, func(tx *Tx) error {
			m, err := tx.Mission(id)
			if err != nil {
				return err
			}
			r, err = tx.AccountUsage(m)
			return err
		})
		elapsed := time.Since(start)
		if err != nil || !r.Eligible || len(r.Accounts) != 2 || r.Spent != requests*2*7 || round > 0 && r.Ledger != digest {
			t.Fatal(err, r)
		}
		digest = r.Ledger
		for _, a := range r.Accounts {
			if a.Receipts != requests || a.Input != requests*800 || a.Output != requests*30 || a.Charged != requests*7 || a.Repeated != 0 {
				t.Fatal(a)
			}
		}
		raw, _ := json.Marshal(r)
		t.Logf("snapshot %d · %d synthetic receipts · %d account totals · %d bytes · %v", round+1, requests*2, len(r.Accounts), len(raw), elapsed)
	}
}
