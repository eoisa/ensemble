package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/intake"
	"github.com/eoisa/isa-harness/internal/project"
	"github.com/eoisa/isa-harness/internal/providers"
	"github.com/eoisa/isa-harness/internal/publication"
)

const pilotConfig = "../../examples/staging/publication/workspace.json"
const pilotScope = "acme/product"

func pilotWrite(t *testing.T, dir, file string, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, file+".json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	return raw
}

// Build the real offline plans using both provider routes. A fake
// remote response is distinguishable from a local preview only by the
// operator's custody of the evidence. No credential is installed.
func pilotFixture(t *testing.T, dir string) (pilotInputs, core.PilotRecord, publication.PublicationAudit, accountStatement) {
	t.Helper()
	cfg, err := config.Read(pilotConfig)
	if err != nil {
		t.Fatal(err)
	}
	w := cfg.Workspaces[0]
	start := time.Date(2025, 9, 24, 12, 0, 0, 0, time.UTC)
	pre, post := start.Add(-time.Hour), start.Add(2*time.Hour)
	h := func(x string) string { return strings.Repeat(x, 64) }
	g := core.GitHubRecord{Scope: w.Scope, Mission: "mission_test", Revision: 1, Snapshot: w.GitHub.Snapshot, Binding: w.Binding(), Paths: w.GitHub.Files,
		Base: core.GitHubCommit{Commit: strings.Repeat("a", 40), Files: h("1")}, Commits: []core.GitHubCommit{{Commit: strings.Repeat("b", 40), Files: h("2")}},
		Pull: "https://github.com/acme/delivery/pull/42", Comment: "https://github.com/acme/delivery/issues/5#issuecomment-9007199254740993"}
	g.Record = g.Digest()
	files := []intake.File{{Path: g.Paths[0], Bytes: 22, SHA256: h("3")}}
	src := intake.Receipt{Base: g.Base.Commit, Files: files, FilesDigest: g.Base.Files, Action: "created", Checks: 48, Bytes: 834, SHA256: h("4"),
		Selection: &intake.Selection{Checker: w.Sandbox.Digest, Selected: "Return", Areas: []intake.Finding{
			{Group: "Return", Files: files, Checks: project.CheckInfo{Count: 48}, Passed: 23, Missing: 4, Trials: 15, Decision: "selected"},
		}}}
	s := splitReceipt{Input: src.SHA256, Source: h("5"), Private: w.Sandbox.Function.SHA256, Review: w.Sandbox.Function.Review, Checker: w.Sandbox.Digest, Passed: 23, Total: 48}
	before, err := publication.ReviewDestination(t.Context(), cfg, w.Scope, src, "")
	if err != nil {
		t.Fatal(err)
	}
	before.Mode, before.CheckedAt, before.TokenRevoked = "verified", &pre, true
	after, err := publication.AuditPublication(t.Context(), cfg, w.Scope, g, "")
	if err != nil {
		t.Fatal(err)
	}
	after.Mode, after.CheckedAt, after.TokenRevoked = "verified", &post, true
	meta, err := providers.ReviewModels(t.Context(), cfg, w.Scope, "")
	if err != nil {
		t.Fatal(err)
	}
	meta.Mode, meta.CheckedAt = "metadata", &pre
	u := core.UsageReport{Scope: w.Scope, Mission: g.Mission, Revision: g.Revision, Generation: 3, State: "delivered", Ledger: h("7"), Eligible: true}
	bill := accountStatement{Mission: g.Mission, Ledger: u.Ledger, Currency: "USD"}
	seen := map[string]bool{}
	for i, c := range meta.Checks {
		value := map[string]any{"id": c.Model}
		if c.Provider == "anthropic" {
			value["lifecycle"], value["maxInput"], value["maxOutput"] = "active", 1000000, 200000
		}
		raw, _ := json.Marshal(value)
		if err := json.Unmarshal(raw, &meta.Checks[i].Metadata); err != nil {
			t.Fatal(err)
		}
		acct := w.Routes[c.Uses[0].Role].QuotaID()
		if seen[acct] {
			continue
		}
		seen[acct] = true
		in, tokens, cost := int64(100), int64(17), int64(234+i)
		u.Accounts = append(u.Accounts, core.AccountUsage{Provider: c.Provider, Account: acct, First: start, Last: start.Add(time.Minute),
			Input: in, Output: tokens, Receipts: 1, Charged: cost})
		u.Spent += cost
		bill.Accounts = append(bill.Accounts, statementRow{c.Provider, acct, &in, &tokens, &cost})
	}
	slices.Reverse(bill.Accounts)
	r := core.PilotRecord{Version: 1, Preview: h("6"), GitHub: g, Usage: u, SourceReview: s.Review, Budget: 2000, OwnerChecked: true,
		Checks: &core.CheckScores{Baseline: s.Passed, Candidate: s.Total, Total: s.Total}, Created: start, Updated: start.Add(time.Hour)}
	r.Record = r.Digest()
	if !r.Consistent() || len(u.Accounts) < 2 {
		t.Fatal("expected a mixed account record")
	}
	p := pilotInputs{Selection: src, Split: s, Models: meta, Destination: before,
		Launch: core.PilotLaunch{Preview: r.Preview, At: pre, Scope: g.Scope, Snapshot: g.Snapshot, Binding: g.Binding, SourceReview: r.SourceReview, Budget: r.Budget, OwnerChecks: r.OwnerChecked}}
	pilotWrite(t, dir, "launch", p.Launch)
	pilotWrite(t, dir, "selection", src)
	pilotWrite(t, dir, "receipt", s)
	pilotWrite(t, dir, "destination", before)
	pilotWrite(t, dir, "models", meta)
	pilotWrite(t, dir, "pilot", r)
	pilotWrite(t, dir, "audit", after)
	pilotWrite(t, dir, "statement", bill)
	return p, r, after, bill
}

func TestPilotRecord(t *testing.T) {
	dir := t.TempDir()
	_, r, _, _ := pilotFixture(t, dir)
	var changed atomic.Bool
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != "GET" || req.URL.String() != "/v1/missions/mission_test/pilot-record" || req.Header.Get("Authorization") != "Bearer test" {
			t.Error("wrong request")
		}
		v := r
		if changed.Load() {
			v.Usage.Spent++
		}
		json.NewEncoder(w).Encode(v)
	}))
	defer endpoint.Close()
	c := apiClient{endpoint.URL, "product", "test"}
	var out bytes.Buffer
	var got core.PilotRecord
	if err := c.pilotRecord(t.Context(), r.GitHub.Mission, &out); err != nil || json.Unmarshal(out.Bytes(), &got) != nil || !reflect.DeepEqual(r, got) {
		t.Fatal("record", err)
	}
	changed.Store(true)
	out.Reset()
	if err := c.pilotRecord(t.Context(), r.GitHub.Mission, &out); err == nil || out.Len() != 0 {
		t.Fatal("changed usage returned")
	}
}

func TestPilotReview(t *testing.T) {
	dir := t.TempDir()
	p, r, a, bill := pilotFixture(t, dir)
	var out bytes.Buffer
	run := func(args ...string) error { out.Reset(); return pilotCommand(t.Context(), pilotConfig, args, &out) }
	var plan pilotPlan
	prepare := []string{"pilot-plan", pilotScope, dir, "2000"}
	if err := run(prepare...); err != nil || json.Unmarshal(out.Bytes(), &plan) != nil || len(plan.Plan) != 64 || plan.Preview != r.Preview || plan.LaunchBudget != r.Budget || !plan.PrivateTests || plan.Baseline != 23 || plan.Total != 48 {
		t.Fatal("plan", err)
	}
	pilotWrite(t, dir, "plan", plan)
	args := []string{"pilot-review", pilotScope, dir, r.GitHub.Mission, plan.Plan, r.Record}
	var report pilotComparison
	if err := run(args...); err != nil || json.Unmarshal(out.Bytes(), &report) != nil || report.Revision != r.GitHub.Revision || report.Checks.Candidate != 48 ||
		report.Accounts != len(bill.Accounts) || report.Comparison != "matched" || !report.OwnerChecked || report.Spent != r.Usage.Spent || report.Maximum != 2000 ||
		report.Head != a.Head || report.Pull != r.GitHub.Pull || report.Comment != r.GitHub.Comment || strings.Contains(out.String(), bill.Accounts[0].Account) {
		t.Fatal("joint review", err)
	}
	reject := func(args []string) {
		t.Helper()
		err := run(args...)
		if err == nil || out.Len() != 0 || strings.Contains(err.Error(), dir) || strings.Contains(err.Error(), bill.Accounts[0].Account) {
			t.Fatal("invalid review returned data or local evidence", err)
		}
	}
	for _, v := range [][]string{nil, {}, {"pilot-plan"}, {"pilot-review"}, args[:5], prepare[:3], {"pilot-plan", pilotScope, dir, "0"}, {"pilot-plan", "other/product", dir, "1000"}, {"pilot-plan", pilotScope, dir, "9999999999"}, {"pilot-plan", pilotScope, dir, "+2"}} {
		reject(v)
	}
	for _, i := range []int{1, 3, 4, 5} {
		v := slices.Clone(args)
		v[i] = strings.Repeat("a", 64)
		if i == 1 {
			v[i] = "other/product"
		}
		reject(v)
	}
	// Recompute both record digests. A self-consistent export from
	// another run must still disagree with the other evidence.
	for name, edit := range map[string]func(*core.PilotRecord){
		"absent-preview":        func(q *core.PilotRecord) { q.Preview = "" },
		"wrong-preview":         func(q *core.PilotRecord) { q.Preview = strings.Repeat("a", 64) },
		"lower-budget":          func(q *core.PilotRecord) { q.Budget-- },
		"revision":              func(q *core.PilotRecord) { q.GitHub.Revision++; q.Usage.Revision++ },
		"late-start":            func(q *core.PilotRecord) { q.Created = q.Created.Add(-2 * time.Hour) },
		"another-account":       func(q *core.PilotRecord) { q.Usage.Accounts[0].Account = strings.Repeat("e", 64) },
		"after-delivery":        func(q *core.PilotRecord) { q.Usage.Accounts[0].Last = q.Updated.Add(time.Second) },
		"withdrawn":             func(q *core.PilotRecord) { q.Usage.State = "cancelled" },
		"repeated":              func(q *core.PilotRecord) { q.Usage.Accounts[0].Repeated = 1; q.Usage.Eligible = false },
		"different-start-limit": func(q *core.PilotRecord) { q.SinglePilot = true },
		"missing-file-policy":   func(q *core.PilotRecord) { q.EachFileChecked = true },
		"owner-verdict":         func(q *core.PilotRecord) { q.OwnerChecked = false },
		"more-spend":            func(q *core.PilotRecord) { q.Budget++ },
		"private-source":        func(q *core.PilotRecord) { q.SourceReview = strings.Repeat("7", 64) },
		"regression":            func(q *core.PilotRecord) { q.Checks.Candidate-- },
		"baseline":              func(q *core.PilotRecord) { q.Checks.Baseline++ },
		"no-verdict":            func(q *core.PilotRecord) { q.Checks = nil },
		"stale-mission":         func(q *core.PilotRecord) { q.Usage.Mission = "mission_other" },
		"changed-base":          func(q *core.PilotRecord) { q.GitHub.Base.Commit = strings.Repeat("c", 40) },
		"changed-files":         func(q *core.PilotRecord) { q.GitHub.Paths = append(q.GitHub.Paths, "src/other.js") },
		"changed-pr":            func(q *core.PilotRecord) { q.GitHub.Pull = "https://github.com/acme/delivery/pull/43" },
		"different-binding":     func(q *core.PilotRecord) { q.GitHub.Binding = strings.Repeat("a", 64) },
	} {
		t.Run(name, func(t *testing.T) {
			q := r
			checks := *r.Checks
			q.Checks = &checks
			q.Usage.Accounts = slices.Clone(r.Usage.Accounts)
			edit(&q)
			q.GitHub.Record = q.GitHub.Digest()
			q.Record = q.Digest()
			pilotWrite(t, dir, "pilot", q)
			v := slices.Clone(args)
			v[5] = q.Record
			if err := run(v...); err == nil || out.Len() != 0 {
				t.Fatal("mismatched delivery returned data")
			}
		})
	}
	pilotWrite(t, dir, "pilot", r)
	for _, edit := range []func(*publication.PublicationAudit){
		func(x *publication.PublicationAudit) { x.Mode = "offline" },
		func(x *publication.PublicationAudit) { x.TokenRevoked = false },
		func(x *publication.PublicationAudit) { x.Head = strings.Repeat("c", 40) },
		func(x *publication.PublicationAudit) { x.CheckedAt = &r.Created },
		func(x *publication.PublicationAudit) { x.Checks = map[string]int64{"different": 22} },
		func(x *publication.PublicationAudit) { x.Issue++ },
		func(x *publication.PublicationAudit) { x.Comment += "0" },
	} {
		v := a
		edit(&v)
		pilotWrite(t, dir, "audit", v)
		reject(args)
	}
	pilotWrite(t, dir, "audit", a)
	for _, edit := range []func(*accountStatement){
		func(b *accountStatement) { b.Ledger = strings.Repeat("9", 64) },
		func(b *accountStatement) { b.Accounts = b.Accounts[1:] },
		func(b *accountStatement) { b.Accounts[0] = b.Accounts[1] },
		func(b *accountStatement) { other := *b.Accounts[0].Micros + 1; b.Accounts[0].Micros = &other },
		func(b *accountStatement) { b.Accounts[0].Input = nil },
	} {
		v := bill
		v.Accounts = slices.Clone(bill.Accounts)
		edit(&v)
		pilotWrite(t, dir, "statement", v)
		reject(args)
	}
	pilotWrite(t, dir, "statement", bill)
	v := plan
	v.Max++
	pilotWrite(t, dir, "plan", v)
	reject(args)
	pilotWrite(t, dir, "plan", plan)
	// Compare private launch terms before permitting a positive report.
	for _, edit := range []func(*core.PilotLaunch){
		func(x *core.PilotLaunch) { x.Binding = strings.Repeat("3", 64) },
		func(x *core.PilotLaunch) { x.Snapshot = "unrelated" },
		func(x *core.PilotLaunch) { x.Preview = "bad" },
		func(x *core.PilotLaunch) { x.At = time.Time{} },
		func(x *core.PilotLaunch) { x.Scope.Tenant = "other" },
		func(x *core.PilotLaunch) { x.SourceReview = strings.Repeat("b", 64) },
		func(x *core.PilotLaunch) { x.OwnerChecks = false },
		func(x *core.PilotLaunch) { x.SinglePilot = true },
		func(x *core.PilotLaunch) { x.Budget++ },
	} {
		c := p.Launch
		edit(&c)
		pilotWrite(t, dir, "launch", c)
		reject(prepare)
		reject(args)
	}
	// Rebuilding a syntactically valid plan for a different preview,
	// approval time or smaller budget cannot bless this delivery.
	for _, edit := range []func(*core.PilotLaunch){
		func(x *core.PilotLaunch) { x.Preview = strings.Repeat("a", 64) },
		func(x *core.PilotLaunch) { x.At = r.Created.Add(time.Second) },
		func(x *core.PilotLaunch) { x.Budget-- },
	} {
		c := p.Launch
		edit(&c)
		pilotWrite(t, dir, "launch", c)
		var other pilotPlan
		if err := run(prepare...); err != nil || json.Unmarshal(out.Bytes(), &other) != nil {
			t.Fatal("plan", err)
		}
		pilotWrite(t, dir, "plan", other)
		v := slices.Clone(args)
		v[4] = other.Plan
		reject(v)
	}
	pilotWrite(t, dir, "launch", p.Launch)
	pilotWrite(t, dir, "plan", plan)
	// A different source and a different checker cannot reuse a plan.
	s := p.Split
	s.Private = strings.Repeat("7", 64)
	pilotWrite(t, dir, "receipt", s)
	reject(prepare)
	reject(args)
	pilotWrite(t, dir, "receipt", p.Split)
	if err := run(args...); err != nil {
		t.Fatal("valid evidence after restoring all files", err)
	}
	d := p.Destination
	d.TokenRevoked = false
	pilotWrite(t, dir, "destination", d)
	reject(prepare)
	pilotWrite(t, dir, "destination", p.Destination)
	m := p.Models
	m.Mode = "offline"
	pilotWrite(t, dir, "models", m)
	reject(prepare)
	m = p.Models
	m.Checks[0].Metadata = nil
	pilotWrite(t, dir, "models", m)
	reject(prepare)
}
