package sandbox

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
)

func TestIsolatedPairChecker(t *testing.T) {
	module := os.Getenv("ISA_TEST_INVITE_MODULE")
	if module == "" || testing.Short() {
		t.Skip("use make checker")
	}
	wasm, err := os.ReadFile(module)
	if err != nil {
		t.Fatal(err)
	}
	c := config.Sandbox{Module: module, TestProgress: true, Digest: core.Digest(wasm), Snapshot: "src_entry"}
	const file = "examples/intake/entry.js"
	raw, err := os.ReadFile("../../examples/intake/entry-plan.json")
	if err != nil {
		t.Fatal(err)
	}
	var s project.Submission
	if err = json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	code, err := os.ReadFile("../../" + file)
	if err != nil {
		t.Fatal(err)
	}
	s.Files = map[string]string{file: string(code)}
	s.Base = strings.Repeat("a", 40)
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := Detach(t.Context(), &Evaluator{}, data, false); err == nil || !strings.Contains(err.Error(), "pairStatements") {
		t.Fatal("unexpected connected profile", err)
	}
	s.ID = c.Snapshot
	info, err := s.Checks.Inspect(s.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	a := project.Edit{Path: file, Before: "  if (!verified && !accepted) return \"review\";\n", After: "  if (!verified || !accepted) return \"review\";\n"}
	b := project.Edit{Path: file, Before: "  if (taken > limit) return \"wait\";\n", After: "  if (taken >= limit) return \"wait\";\n"}
	both, ok := info.Pair(s.Snapshot, a, b)
	if !ok {
		t.Fatal("unrepresentable pair")
	}
	build := func(e project.Edit) core.Job {
		next, _, err := s.Apply([]project.Edit{e})
		if err != nil {
			t.Fatal(err)
		}
		return core.Job{
			Mission:  core.Mission{Mode: core.Local, LocalModel: core.DeviceModel, Snapshot: s.ID, Deliverable: "change", Checks: &info, Editable: []string{file}},
			Task:     core.Task{Role: "verifier", Grant: core.Grant{Verify: true}, Provider: "local/wasi-function-checker"},
			Snapshot: s.Snapshot, Checks: s.Checks, Artifacts: []core.Artifact{{Base: s.Hash(), Hash: next.Hash(), Edits: []project.Edit{e}}},
		}
	}
	for i, e := range []project.Edit{a, b, both} {
		r := Verify(t.Context(), c, build(e))
		if r.Failure != "" || r.Verified != (i == 2) || r.Scores == nil || *r.Scores != (core.CheckScores{Baseline: 20, Candidate: []int{44, 24, 48}[i], Total: 48}) || r.Tests[0].Empty() || r.Tests[1].Empty() {
			t.Fatalf("edit %d: %s %v", i, r.Failure, r.Scores)
		}
	}
	third := both
	third.After = strings.Replace(third.After, "  return \"start\";", "  return \"skip\";", 1)
	forged := build(both)
	checks := *s.Checks
	checks.PairStatements = false
	forged.Checks = &checks
	blind := build(both)
	single := info
	single.PairStatements = false
	blind.Mission.Checks = &single
	for i, j := range []core.Job{build(third), forged, blind} {
		r := Verify(t.Context(), c, j)
		if r.Failure == "" || r.Scores != nil || r.Verified {
			t.Fatal("unchecked scope", i)
		}
	}
}
