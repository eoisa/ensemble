package core

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestResponseLookup(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	other := seed(t, s)
	ref := "resp_View.1-9"
	q := ResponseQuery{Provider: "openai", SHA256: Digest([]byte(ref))}
	lookup := func(who Principal, query ResponseQuery, want error) ResponseTrace {
		t.Helper()
		var got ResponseTrace
		e := s.View(t.Context(), who, func(tx *Tx) error {
			var err error
			got, err = tx.ResponseTrace(query)
			return err
		})
		if !errors.Is(e, want) {
			t.Fatalf("lookup got %v, want %v", e, want)
		}
		return got
	}
	lookup(p, q, ErrMissing)
	lookup(p, ResponseQuery{"openai", strings.ToUpper(q.SHA256)}, ErrInvalid)
	lookup(p, ResponseQuery{"local", q.SHA256}, ErrInvalid)
	id := forkMany(t, s, p, 500, "researcher", "analyst", "reviewer")
	price := func(Scope, Mission, Task) (Quote, error) {
		return Quote{Provider: "openai/one", Account: Digest([]byte("pool")), Tokens: 100, RequestsPerMinute: 20, TokensPerMinute: 5000, Concurrent: 3, MaxCost: 40}, nil
	}
	jobs, err := s.ClaimBatch(t.Context(), p.Scope, price, 3)
	if err != nil || len(jobs) != 3 {
		t.Fatal(err, len(jobs))
	}
	for i, j := range jobs[:2] {
		if err := s.Complete(t.Context(), j, Outcome{Input: 12, Output: 4, Reference: ref, Charge: 6, Failure: "retry", Retryable: true}); err != nil {
			t.Fatal(err)
		}
		trace := lookup(p, q, nil)
		if trace.ResponseQuery != q || trace.Scope != p.Scope || len(trace.Matches) != i+1 || trace.Multiple != (i == 1) || trace.More {
			t.Fatal("wrong matches", trace)
		}
		unique := map[string]bool{}
		for _, hit := range trace.Matches {
			if hit.Mission != id || hit.Owner != p.User || hit.Model != "one" || hit.Account != Digest([]byte("pool")) || hit.Input != 12 || hit.Output != 4 || hit.Charged != 6 || hit.Reserved != 40 || len(hit.Chain) != 2 || hit.Chain[0].Role != "lead" || hit.Revision != 1 || hit.Issued.IsZero() || unique[hit.Attempt] {
				t.Fatal("missing worker attribution", hit)
			}
			unique[hit.Attempt] = true
		}
		b, _ := json.Marshal(trace)
		if !unique[j.Task.Attempt] || strings.Contains(string(b), ref) || strings.Contains(string(b), "Inspect supplied inputs") {
			t.Fatal("wrong assignment or private detail")
		}
	}
	lookup(other, q, ErrMissing)
	for _, role := range []string{"sam", "zoe"} {
		lookup(Principal{p.Scope, role}, q, ErrDenied)
	}
	lookup(p, ResponseQuery{"anthropic", q.SHA256}, ErrMissing)
	lookup(p, ResponseQuery{"openai", Digest([]byte(strings.ToLower(ref)))}, ErrMissing)
	// A manual resolution cannot be found as if it were the provider's ID.
	runCommand(t, s, p, id, Control{Action: "pause"})
	mustWrite(t, s, p, func(tx *Tx) error {
		_, err := tx.ReconcileExpense(jobs[2].Task.Attempt, "operator_private_note")
		return err
	})
	lookup(p, ResponseQuery{"openai", Digest([]byte("operator_private_note"))}, ErrMissing)
	if hit := lookup(p, q, nil); len(hit.Matches) != 2 {
		t.Fatal(hit)
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		m, err := tx.Mission(id)
		if err != nil {
			return err
		}
		m.Withheld = m.Revision
		tx.putMission(&m)
		return tx.failure
	})
	lookup(p, q, ErrMissing)
}

func TestResponseOverflow(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	q := ResponseQuery{"anthropic", Digest([]byte("msg_measured"))}
	for batch := 0; batch < 2; batch++ {
		roles := strings.Fields(strings.Repeat("analyst ", 11))
		id := forkMany(t, s, p, 2000, roles...)
		jobs, err := s.ClaimBatch(t.Context(), p.Scope, func(Scope, Mission, Task) (Quote, error) {
			return Quote{Provider: "anthropic/model", Account: Digest([]byte(fmt.Sprint("pool", batch))), Tokens: 100, RequestsPerMinute: 80, TokensPerMinute: 10000, Concurrent: 16, MaxCost: 40}, nil
		}, 11)
		if err != nil || len(jobs) != 11 {
			t.Fatal(err, len(jobs))
		}
		for _, j := range jobs {
			if err := s.Complete(t.Context(), j, Outcome{Input: 10, Output: 2, Reference: "msg_measured", Charge: 6, Failure: "retry", Retryable: true}); err != nil {
				t.Fatal(err)
			}
		}
		runCommand(t, s, p, id, Control{Action: "pause"})
	}
	if err := s.View(t.Context(), p, func(tx *Tx) error {
		trace, err := tx.ResponseTrace(q)
		if err != nil {
			return err
		}
		if !trace.Multiple || !trace.More || len(trace.Matches) != responsePage {
			t.Fatal("hidden overflow", trace)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func verifyResponseReadPlan(t *testing.T, s *Store, p Principal) {
	t.Helper()
	digest := sha256.Sum256([]byte("receipt_17500"))
	if err := s.View(t.Context(), p, func(tx *Tx) error {
		var result []struct {
			Plan struct {
				Rows  int `json:"Actual Rows"`
				Hits  int `json:"Shared Hit Blocks"`
				Reads int `json:"Shared Read Blocks"`
			} `json:"Plan"`
		}
		if err := tx.db.QueryRow(tx.ctx, "EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) "+responseLookupSQL, digest[:], p.Tenant, p.Space, "openai", responsePage+1).Scan(&result); err != nil {
			return err
		}
		if len(result) != 1 {
			return errors.New("missing response plan")
		}
		v := result[0].Plan
		if v.Rows != 1 || v.Hits+v.Reads < 1 || v.Hits+v.Reads > 150 {
			return fmt.Errorf("lookup scanned too much or returned the wrong receipts: %+v", v)
		}
		t.Logf("response object lookup across 35,000 ledger rows · %d page visits", v.Hits+v.Reads)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
