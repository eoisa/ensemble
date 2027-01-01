package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"time"

	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/strictjson"
)

type statementRow struct {
	Provider string `json:"provider"`
	Account  string `json:"account"`
	Input    *int64 `json:"input"`
	Output   *int64 `json:"output"`
	Micros   *int64 `json:"micros"`
}
type accountStatement struct {
	Mission  string         `json:"mission"`
	Ledger   string         `json:"ledgerSHA256"`
	Currency string         `json:"currency"`
	Accounts []statementRow `json:"accounts"`
}

type accountDelta struct {
	Provider string `json:"provider"`
	Account  string `json:"account"`
	Input    int64  `json:"input"`
	Output   int64  `json:"output"`
	Micros   int64  `json:"micros"`
}
type accountComparison struct {
	core.UsageReport
	Statement string         `json:"statementSHA256,omitempty"`
	Status    string         `json:"comparison"`
	Delta     []accountDelta `json:"statementMinusLedger,omitempty"`
}

func (r *accountComparison) compare(data []byte) error {
	var s accountStatement
	if strictjson.Decode(bytes.NewReader(data), &s, 4<<20) != nil || s.Currency != "USD" || len(s.Accounts) == 0 {
		return errors.New("expected a USD statement with one total per paid account")
	}
	if s.Mission != r.Mission || s.Ledger != r.Ledger {
		return errors.New("statement belongs to another mission or ledger snapshot")
	}
	if !r.Eligible || !r.Comparable() {
		return errors.New("inspect ensemble usage before comparing. The mission needs to stop with settled, distinct provider receipts")
	}
	byAccount := map[[2]string]statementRow{}
	for _, a := range s.Accounts {
		key := [2]string{a.Provider, a.Account}
		if _, ok := byAccount[key]; ok || a.Input == nil || a.Output == nil || a.Micros == nil || *a.Input < 0 || *a.Output < 0 || *a.Micros < 0 {
			return errors.New("statement requires distinct provider accounts with explicit nonnegative input, output and micros")
		}
		byAccount[key] = a
	}
	r.Statement = core.Digest(data)
	r.Status = "equal"
	for _, a := range r.Accounts {
		key := [2]string{a.Provider, a.Account}
		row, ok := byAccount[key]
		if !ok || len(byAccount) != len(r.Accounts) {
			return errors.New("statement and ledger must cover exactly the same provider accounts")
		}
		d := accountDelta{a.Provider, a.Account, *row.Input - a.Input, *row.Output - a.Output, *row.Micros - a.Charged}
		r.Delta = append(r.Delta, d)
		if d.Input != 0 || d.Output != 0 || d.Micros != 0 {
			r.Status = "different"
		}
	}
	return nil
}

// The statement stays on the operator's machine. Never attach it or its
// hash to the request, even on failure. No expense state changes here.
func (c apiClient) accountUsage(ctx context.Context, args []string, w io.Writer) error {
	if (len(args) != 1 && (len(args) != 3 || args[1] != "--statement")) || !core.ValidID(args[0]) {
		return errors.New("use ensemble usage MISSION [--statement FILE]")
	}
	var data []byte
	if len(args) == 3 {
		var err error
		data, err = snapshotInput(args[2])
		if err != nil {
			return errors.New("provide a regular statement file of at most 4 MiB")
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	response, err := c.request(ctx, "GET", "/v1/missions/"+args[0]+"/account-usage", nil)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	r := accountComparison{Status: "none"}
	if strictjson.Decode(response.Body, &r.UsageReport, 4<<20) != nil || r.Mission != args[0] || r.Scope.Space != c.space || !r.Consistent() {
		return errors.New("unexpected account usage response")
	}
	if len(args) == 3 {
		if err := r.compare(data); err != nil {
			return err
		}
	}
	if err := json.NewEncoder(w).Encode(r); err != nil {
		return err
	}
	if r.Status == "different" {
		return errors.New("statement differs from recorded usage or spend")
	}
	return nil
}
