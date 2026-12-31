package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/staging"
)

func TestStageCommand(t *testing.T) {
	const policy = "../../examples/staging/workspace.json"
	const plan = "../../examples/staging/plan.json"
	spec, err := os.ReadFile(plan)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ACME_OPENAI_TOKEN", "SYNTHETIC")
	t.Setenv("ACME_OIDC_SECRET", "SYNTHETIC")
	t.Setenv("ISA_DATABASE_URL", "SYNTHETIC")
	t.Setenv("ISA_ADMIN_URL", "SYNTHETIC")
	var out bytes.Buffer
	if err := stage(policy, []string{plan}, &out); err != nil || !strings.Contains(out.String(), staging.Environment) || strings.Contains(out.String(), "SYNTHETIC") {
		t.Fatal("stage is not an offline render", err)
	}
	badFile := filepath.Join(t.TempDir(), "plan.json")
	for _, bad := range []string{
		"{}", "[]", string(spec) + string(spec),
		`{"namespace":"other",` + string(spec[1:]),
		`{"admin":"SYNTHETIC",` + string(spec[1:]),
		strings.Repeat(" ", 128<<10) + string(spec),
	} {
		if err := os.WriteFile(badFile, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		out.Reset()
		if err := stage(policy, []string{badFile}, &out); err == nil || out.Len() != 0 || strings.Contains(err.Error(), "SYNTHETIC") {
			t.Fatal("invalid plan accepted or echoed")
		}
	}
	for _, args := range [][]string{{}, {""}, {plan, plan}} {
		out.Reset()
		if stage(policy, args, &out) == nil || out.Len() != 0 {
			t.Fatal("only one plan allowed")
		}
	}
	t.Setenv("ISA_CONFIG", policy)
	t.Setenv(staging.Environment, "SYNTHETIC")
	for _, cmd := range []string{"stage", "init", "db-access", "retirement", "migrate", "sync", "serve", "worker", "probe"} {
		if err := run(t.Context(), []string{cmd}); err == nil || !strings.Contains(err.Error(), "staged") || strings.Contains(err.Error(), "SYNTHETIC") {
			t.Fatal("invalid stage reached command", cmd, err)
		}
	}
}

func TestReviewStages(t *testing.T) {
	const policy = "../../examples/staging/workspace.json"
	const plan = "../../examples/staging/plan.json"
	t.Setenv("ISA_CONFIG", "unrelated-local-sentinel")
	t.Setenv("ACME_OPENAI_TOKEN", "unrelated-local-sentinel")
	var out bytes.Buffer
	err := reviewStages([]string{policy, plan, policy, plan}, &out)
	var report staging.Review
	if err == nil || json.Unmarshal(out.Bytes(), &report) != nil || len(report.Findings) < 5 || report.Workspaces != 2 || report.Requested.Slots != 32 {
		t.Fatal("duplicate plan not reported", err)
	}
	for _, marker := range []string{"sentinel", "acme", "example.org", "192.0.2.18", "isa_pool_", "ACME_OPENAI_TOKEN"} {
		if strings.Contains(out.String()+err.Error(), marker) {
			t.Error("configuration leaked into the review")
		}
	}
	file := filepath.Join(t.TempDir(), "private-sentinel")
	if err := os.WriteFile(file, []byte(`{"bad-sentinel":"secret-sentinel"}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{nil, {policy, plan}, {policy, plan, policy}, {policy, plan, policy, file}, {policy, plan, file, plan}, {policy, plan, file + "-absent", plan}} {
		out.Reset()
		err := reviewStages(args, &out)
		if err == nil || out.Len() != 0 || strings.Contains(err.Error(), "sentinel") {
			t.Fatal("bad or partial report", err)
		}
	}
}
