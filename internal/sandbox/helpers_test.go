package sandbox

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
)

func TestIsolatedJointChecker(t *testing.T) {
	module := os.Getenv("ISA_TEST_INVITE_MODULE")
	if module == "" || testing.Short() {
		t.Skip("use make checker")
	}
	wasm, err := os.ReadFile(module)
	if err != nil {
		t.Fatal(err)
	}
	c := config.Sandbox{Module: module, TestProgress: true, Digest: core.Digest(wasm), Snapshot: "src_joint"}
	raw, err := os.ReadFile("../../examples/return.json")
	if err != nil {
		t.Fatal(err)
	}
	var s project.Submission
	if err = json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	s.ID = c.Snapshot
	// Undeclared code cannot be loaded by the guest.
	s.Files["src/other.js"] = "throw 'undeclared';"
	info, err := s.Checks.Inspect(s.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	edits := []project.Edit{
		{Path: info.Path, Before: "  if (!member && !consent) return \"denied\";\n", After: "  if (!member || !consent) return \"denied\";\n"},
		{Path: s.Checks.Helpers[0].Path, Before: "  return ageMinutes <= 30;\n", After: "  return ageMinutes < 30;\n"},
	}
	build := func(group []project.Edit) core.Job {
		next, _, err := s.Apply(group)
		if err != nil {
			t.Fatal(err)
		}
		return core.Job{
			Mission:  core.Mission{Mode: core.Local, LocalModel: core.DeviceModel, Snapshot: s.ID, Deliverable: "change", Checks: &info, Helpers: s.Checks.Helpers},
			Task:     core.Task{Role: "verifier", Grant: core.Grant{Verify: true}, Provider: "local/wasi-function-checker"},
			Snapshot: s.Snapshot, Checks: s.Checks, Artifacts: []core.Artifact{{Base: s.Hash(), Hash: next.Hash(), Edits: group}},
		}
	}
	for i, group := range [][]project.Edit{edits[:1], edits[1:], edits} {
		r := Verify(t.Context(), c, build(group))
		if r.Failure != "" || r.Verified != (i == 2) || r.Scores == nil || *r.Scores != (core.CheckScores{Baseline: 23, Candidate: []int{47, 24, 48}[i], Total: 48}) || r.Tests[0].Empty() || r.Tests[1].Empty() {
			t.Fatalf("group %d %v %v %v", i, r.Action, r.Failure, r.Scores)
		}
	}
	for _, change := range []func(*core.Job){
		func(j *core.Job) { j.Mission.Helpers = nil },
		func(j *core.Job) { other := *j.Checks; other.Helpers = nil; j.Checks = &other },
		func(j *core.Job) {
			j.Artifacts[0].Edits = []project.Edit{{Path: "src/other.js", Before: "throw", After: "return"}}
		},
	} {
		j := build(edits)
		change(&j)
		if r := Verify(t.Context(), c, j); r.Verified || r.Failure == "" || r.Scores != nil {
			t.Fatal("unbound files or suite", r.Action)
		}
	}
}
