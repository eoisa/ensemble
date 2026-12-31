package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eoisa/isa-harness/internal/core"
)

func TestAccountStatement(t *testing.T) {
	a, b := core.Digest([]byte("A")), core.Digest([]byte("B"))
	r := core.UsageReport{Eligible: true, Scope: core.Scope{Tenant: "test", Space: "space"}, Mission: "run", State: "delivered", Revision: 2, Generation: 4, Spent: 30, Ledger: core.Digest([]byte("ledger")), Accounts: []core.AccountUsage{
		{Provider: "anthropic", Account: a, Input: 3, Output: 4, Charged: 20, Receipts: 2},
		{Provider: "openai", Account: b, Input: 7, Output: 0, Charged: 10, Receipts: 1},
	}}
	for i := range r.Accounts {
		r.Accounts[i].First = time.Unix(1000, 0).UTC()
		r.Accounts[i].Last = time.Unix(1010, 0).UTC()
	}
	if !r.Consistent() {
		t.Fatal("fixture ledger is not consistent")
	}
	bad := r
	bad.Accounts = append([]core.AccountUsage(nil), r.Accounts...)
	bad.Accounts[1].Account = a
	if bad.Consistent() {
		t.Fatal("duplicate account row")
	}
	bad = r
	bad.Spent--
	if bad.Consistent() {
		t.Fatal("different mission spend")
	}
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		raw, _ := io.ReadAll(req.Body)
		if req.Method != "GET" || req.URL.String() != "/v1/missions/run/account-usage" || len(raw) > 0 || req.Header.Get("Authorization") != "Bearer secret" || strings.Contains(fmt.Sprint(req.Header), a) {
			t.Error("unexpected request")
		}
		if err := json.NewEncoder(w).Encode(r); err != nil {
			t.Error(err)
		}
	}))
	defer endpoint.Close()
	c := apiClient{endpoint.URL, "space", "secret"}
	var out bytes.Buffer
	if err := c.accountUsage(t.Context(), []string{"run"}, &out); err != nil || !strings.Contains(out.String(), `"comparison":"none"`) {
		t.Fatal(out.String(), err)
	}
	raw := fmt.Sprintf(`{"mission":"run","ledgerSHA256":"%s","currency":"USD","accounts":[{"provider":"openai","account":"%s","input":7,"output":0,"micros":10},{"provider":"anthropic","account":"%s","input":3,"output":4,"micros":20}]}`, r.Ledger, b, a)
	file := filepath.Join(t.TempDir(), "private.json")
	run := func(data string) error {
		out.Reset()
		if err := os.WriteFile(file, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		return c.accountUsage(t.Context(), []string{"run", "--statement", file}, &out)
	}
	if err := run(raw); err != nil || !strings.Contains(out.String(), `"comparison":"equal"`) || !strings.Contains(out.String(), core.Digest([]byte(raw))) {
		t.Fatal(out.String(), err)
	}
	for _, pair := range [][2]string{
		{`"input":7`, `"input":6`}, {`"output":0`, `"output":2`}, {`"micros":20`, `"micros":18`},
	} {
		err := run(strings.Replace(raw, pair[0], pair[1], 1))
		if err == nil || !strings.Contains(out.String(), `"comparison":"different"`) || !strings.Contains(out.String(), "statementMinusLedger") {
			t.Fatal(pair, err, out.String())
		}
	}
	// Equal total spend cannot hide two wrong accounts.
	changed := strings.NewReplacer(`"micros":20`, `"micros":10`, `"micros":10`, `"micros":20`).Replace(raw)
	if err := run(changed); err == nil || !strings.Contains(out.String(), `"micros":-10`) || !strings.Contains(out.String(), `"micros":10`) {
		t.Fatal(out.String(), err)
	}
	for _, pair := range [][2]string{
		{a, b}, {"anthropic", "openai"}, {"run", "other"}, {"USD", "EUR"}, {r.Ledger, a},
		{`"output":0,`, ""}, {`"input":7`, `"input":null`}, {`"input":7`, `"input":-1`},
		{`"micros":10`, `"micros":10.3`}, {`"micros":20`, `"micros":20,"Micros":20`},
		{`"accounts"`, `"private_message":"do-not-print","accounts"`}, {raw, raw + "{}"}, {raw, ""},
	} {
		err := run(strings.Replace(raw, pair[0], pair[1], 1))
		if err == nil || out.Len() > 0 || strings.Contains(err.Error(), "do-not-print") {
			t.Fatalf("invalid statement accepted or echoed %v", err)
		}
	}
	for _, args := range [][]string{nil, {"../bad"}, {"run", "wrong", file}, {"run", "--statement"}, {"run", "--statement", file + "-unreadable"}} {
		if err := c.accountUsage(t.Context(), args, &out); err == nil {
			t.Fatal(args)
		}
	}
	for _, edit := range []func(*core.UsageReport){
		func(v *core.UsageReport) { v.State = "running" },
		func(v *core.UsageReport) { v.Held = 1 },
		func(v *core.UsageReport) { v.Accounts[0].Repeated = 1 },
		func(v *core.UsageReport) { v.Accounts[1].Unverified = 1 },
		func(v *core.UsageReport) { v.Accounts[0].Receipts = 0 },
	} {
		v := r
		v.Accounts = append([]core.AccountUsage(nil), r.Accounts...)
		edit(&v)
		x := accountComparison{UsageReport: v}
		if err := x.compare([]byte(raw)); err == nil || x.Status == "equal" {
			t.Fatal(x)
		}
	}
}
