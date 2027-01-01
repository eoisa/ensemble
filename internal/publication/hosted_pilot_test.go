package publication

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/intake"
	"github.com/eoisa/isa-harness/internal/project"
	"github.com/eoisa/isa-harness/internal/providers"
)

// Carry the actual intake, release and spending evidence across the
// disposable rehearsal. The CLI has no credentials in either phase.
type pilotEvidence struct {
	dir, scope, plan string
	selection, split []byte
}

func (e *pilotEvidence) save(t *testing.T, name string, v any) {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if os.WriteFile(filepath.Join(e.dir, name+".json"), data, 0600) != nil {
		t.Fatal("save pilot evidence", name)
	}
}

func (e *pilotEvidence) run(t *testing.T, positive bool, args ...string) []byte {
	t.Helper()
	c := exec.CommandContext(t.Context(), os.Getenv("ISA_TEST_CLI"), args...)
	c.Dir = e.dir
	c.Env = []string{"ISA_CONFIG=" + filepath.Join(e.dir, "deployment.json"), "HOME=" + e.dir, "LC_ALL=C"}
	var output, diagnostic bytes.Buffer
	c.Stdout, c.Stderr = &output, &diagnostic
	err := c.Run()
	if positive && err != nil {
		t.Fatalf("%s %v %s", args[0], err, diagnostic.String())
	}
	if !positive && (err == nil || output.Len() != 0 || !bytes.Contains(diagnostic.Bytes(), []byte("statement differs"))) {
		t.Fatal("changed statement was not rejected by the account comparison")
	}
	return output.Bytes()
}

func (e *pilotEvidence) prepare(t *testing.T, cfg *config.Config, src project.Snapshot, limit int64) {
	t.Helper()
	w := cfg.Workspaces[0]
	e.scope = w.Tenant + "/" + w.Space
	e.save(t, "deployment", cfg)
	e.save(t, "selection", json.RawMessage(e.selection))
	e.save(t, "receipt", json.RawMessage(e.split))
	var review intake.Receipt
	if err := json.Unmarshal(e.selection, &review); err != nil {
		t.Fatal(err)
	}
	files := src.Paths()
	server := &fake{t: t, baseCommit: src.Base, file: files[0], before: src.Files[files[0]]}
	if len(files) == 2 {
		server.secondFile, server.secondBefore = files[1], src.Files[files[1]]
	}
	transport := &checkTransport{fake: server}
	before, err := reviewDestination(t.Context(), cfg, w.Scope, review, "", transport)
	if err != nil {
		t.Fatal(err)
	}
	dest, err := reviewDestination(t.Context(), cfg, w.Scope, review, before.Confirmation, transport)
	if err != nil || !dest.TokenRevoked || transport.revoked != 1 || server.posts != 0 {
		t.Fatal("delivery destination", err)
	}
	e.save(t, "destination", dest)
	models, err := providers.ReviewModels(t.Context(), cfg, w.Scope, "")
	if err != nil {
		t.Fatal(err)
	}
	// Synthetic provider discovery responses. Never contact a provider.
	now := time.Now().UTC()
	models.Mode, models.CheckedAt = "metadata", &now
	for i, c := range models.Checks {
		m := map[string]any{"id": c.Model}
		if c.Provider == "anthropic" {
			m["lifecycle"], m["maxInput"], m["maxOutput"] = "active", 1000000, 200000
		}
		raw, _ := json.Marshal(m)
		if err := json.Unmarshal(raw, &models.Checks[i].Metadata); err != nil {
			t.Fatal(err)
		}
	}
	e.save(t, "models", models)
	raw := e.run(t, true, "pilot-plan", e.scope, e.dir, fmt.Sprint(limit))
	expected := w.Sandbox.Function.Holdout != nil && w.Sandbox.Function.Holdout.RequireEachFile
	var plan struct {
		SinglePilot     bool
		RequireEachFile bool
		Plan            string `json:"planSHA256"`
	}
	if json.Unmarshal(raw, &plan) != nil || len(plan.Plan) != 64 || plan.SinglePilot != w.Policy.SinglePilot || plan.RequireEachFile != expected {
		t.Fatal("pilot preparation")
	}
	e.plan = plan.Plan
	e.save(t, "plan", json.RawMessage(raw))
}

func (e *pilotEvidence) compare(t *testing.T, proof core.PilotRecord, audit PublicationAudit) {
	t.Helper()
	e.save(t, "pilot", proof)
	e.save(t, "audit", audit)
	// Mirror the known fixture charges only in this test. A live
	// comparison must use an independently sourced statement.
	rows := []map[string]any{}
	for _, a := range proof.Usage.Accounts {
		rows = append(rows, map[string]any{"provider": a.Provider, "account": a.Account, "input": a.Input, "output": a.Output, "micros": a.Charged})
	}
	if len(rows) == 0 {
		t.Fatal("no account evidence")
	}
	s := map[string]any{"currency": "USD", "ledgerSHA256": proof.Usage.Ledger, "mission": proof.GitHub.Mission, "accounts": rows}
	e.save(t, "statement", s)
	args := []string{"pilot-review", e.scope, e.dir, proof.GitHub.Mission, e.plan, proof.Record}
	raw := e.run(t, true, args...)
	var got struct {
		SinglePilot     bool
		EachFileChecked bool
		Comparison      string
		Spent           int64 `json:"spentMicros"`
		Accounts        int   `json:"modelAccounts"`
		Checks          core.CheckScores
		Head            string
	}
	if json.Unmarshal(raw, &got) != nil || got.Comparison != "matched" || got.SinglePilot != proof.SinglePilot || got.EachFileChecked != proof.EachFileChecked || got.Spent != proof.Usage.Spent || got.Accounts != len(rows) ||
		proof.Checks == nil || got.Checks != *proof.Checks || got.Head != audit.Head {
		t.Fatal("wrong pilot comparison")
	}
	rows[0]["micros"] = proof.Usage.Accounts[0].Charged + 1
	e.save(t, "statement", s)
	e.run(t, false, args...)
	t.Logf("Offline review tied %d account totals to the approved plan, checks and PR. A one-microdollar change was rejected.", got.Accounts)
}
