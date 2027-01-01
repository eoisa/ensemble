package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eoisa/ensemble/internal/staging"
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
	t.Setenv("ENSEMBLE_DATABASE_URL", "SYNTHETIC")
	t.Setenv("ENSEMBLE_ADMIN_URL", "SYNTHETIC")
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
	t.Setenv("ENSEMBLE_CONFIG", policy)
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
	t.Setenv("ENSEMBLE_CONFIG", "unrelated-local-sentinel")
	t.Setenv("ACME_OPENAI_TOKEN", "unrelated-local-sentinel")
	var out bytes.Buffer
	err := reviewStages([]string{policy, plan, policy, plan}, &out)
	var report staging.Review
	if err == nil || json.Unmarshal(out.Bytes(), &report) != nil || len(report.Findings) < 5 || report.Workspaces != 2 || report.Requested.Slots != 32 {
		t.Fatal("duplicate plan not reported", err)
	}
	for _, marker := range []string{"sentinel", "acme", "example.org", "192.0.2.18", "ensemble_pool_", "ACME_OPENAI_TOKEN"} {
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

func TestStageCapacityCommand(t *testing.T) {
	const root = "../../examples/staging/"
	const matrix = "../../web/public/private-policy.ndjson"
	tmp := t.TempDir()
	edit := func(name string, change func(map[string]any)) string {
		t.Helper()
		raw, err := os.ReadFile(root + name)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err = json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		change(m)
		raw, err = json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(tmp, name)
		if err = os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	cfg := edit("workspace.json", func(m map[string]any) {
		w := m["workspaces"].([]any)[0].(map[string]any)
		delete(w, "routes")
		delete(w, "sandbox")
		w["evaluator"] = map[string]any{"engine": "cel-v1", "sha256": strings.Repeat("c", 64), "matrix": map[string]int{"cases": 4096, "jobSeconds": 60, "workerSeconds": 960}}
	})
	plan := edit("plan.json", func(p map[string]any) {
		delete(p, "providers")
		delete(p, "checkersClaim")
		p["workers"].(map[string]any)["matrixChildThreads"] = 1
	})
	t.Setenv("ENSEMBLE_DATABASE_URL", "NEVER_SENT")
	t.Setenv("ACME_OPENAI_TOKEN", "NEVER_SENT")
	var out bytes.Buffer
	run := func(args ...string) error { out.Reset(); return stageCapacity(args, &out) }
	if err := run(cfg, plan, matrix, "16", "0"); err != nil {
		t.Fatal(err)
	}
	var r staging.CapacityCheck
	if err := json.Unmarshal(out.Bytes(), &r); err != nil || r.Current.Remaining != 16 || len(r.Findings) != 0 || len(r.Source) != 64 {
		t.Fatal(r, err)
	}
	if err := run(cfg, plan, matrix, "16", "1"); err == nil || !strings.Contains(out.String(), "retry_allowance") {
		t.Fatal(err, out.String())
	}
	for _, s := range []string{"NEVER_SENT", tmp, "login", "image", "allowLarge", "private.cel", "now < sessionEnd"} {
		if strings.Contains(out.String(), s) {
			t.Fatal("unexpected report contents", s)
		}
	}
	for _, args := range [][]string{{cfg, plan, matrix, "16"}, {cfg, plan, matrix, "16", "01"}, {cfg, plan, matrix, "16", "3"}, {cfg, plan, matrix, "x", "0"}, {cfg, plan, plan, "16", "1"}, {root + "workspace.json", root + "plan.json", matrix, "16", "0"}} {
		if err := run(args...); err == nil || out.Len() != 0 {
			t.Fatal("partial report or accepted invalid input", args, err)
		}
	}
}
