package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
	"github.com/eoisa/isa-harness/internal/sandbox"
)

// This goes through the actual CLI split, then the production verifier
// with exactly the fields it receives from a connected workspace.
func TestSplitSnapshot(t *testing.T) {
	root, digest := prepareFunctionChecker(t)
	read := func(name string) []byte {
		t.Helper()
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	scrub := func(name string, b []byte) {
		t.Helper()
		if err := os.WriteFile(name, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	full := bytes.Replace(read(filepath.Join(root, "return.json")), []byte("onboarding-demo"), []byte(strings.Repeat("a", 40)), 1)
	scrub("prepared.json", full)
	split := func(dir string) ([]byte, error) {
		t.Helper()
		var b bytes.Buffer
		err := snapshotCommand(t.Context(), []string{"split", "--out", dir, "prepared.json"}, &b)
		return b.Bytes(), err
	}
	raw, err := split("release")
	if err != nil {
		t.Fatal(err)
	}
	var result splitReceipt
	source := read("release/source.json")
	path, err := filepath.Abs("release/verifier.json")
	if err != nil {
		t.Fatal(err)
	}
	private := read(path)
	if json.Unmarshal(raw, &result) != nil || result.Input != core.Digest(full) || result.Source != core.Digest(source) ||
		result.Private != core.Digest(private) || result.Checker != digest || result.Passed != 23 || result.Total != 48 ||
		bytes.Contains(raw, []byte("src/")) || bytes.Contains(raw, []byte("private-directory")) ||
		bytes.Contains(source, []byte(`"cases"`)) || bytes.Contains(source, []byte(`"checks"`)) || bytes.Contains(private, []byte(`"files"`)) {
		t.Fatal("wrong split or private data escaped")
	}
	for _, p := range []string{"release", "release/source.json", path} {
		info, err := os.Stat(p)
		if err != nil || info.Mode().Perm()&0077 != 0 {
			t.Fatal("unsafe output")
		}
	}
	var sub project.Submission
	var contract sandbox.FunctionContract
	if json.Unmarshal(source, &sub) != nil || sub.Checks != nil || json.Unmarshal(private, &contract) != nil || len(contract.Tests.Cases) != 48 {
		t.Fatal("split failed")
	}
	sub.ID = "src_contract"
	values, err := sub.Prepare()
	if err != nil || result.Review != project.ReviewHash(sub.Snapshot, project.CheckInfo{}, values) {
		t.Fatal("source review", err)
	}
	p := config.Sandbox{Module: os.Getenv("ISA_TEST_INVITE_MODULE"), TestProgress: true, Digest: digest, Snapshot: sub.ID,
		Function: &config.FunctionPin{File: path, SHA256: result.Private, Review: result.Review}}
	if err := sandbox.Validate(p); err != nil {
		t.Fatal(err)
	}
	edits := []project.Edit{
		{Path: "src/destination.js", Before: "  if (!member && !consent) return \"denied\";\n", After: "  if (!member || !consent) return \"denied\";\n"},
		{Path: "src/invitation.js", Before: "  return ageMinutes <= 30;\n", After: "  return ageMinutes < 30;\n"},
	}
	job := func(x []project.Edit) core.Job {
		next, _, err := sub.Apply(x)
		if err != nil {
			t.Fatal(err)
		}
		return core.Job{
			Mission:  core.Mission{Mode: core.Connected, Snapshot: sub.ID, SourceReview: result.Review, Deliverable: "change"},
			Task:     core.Task{Role: "verifier", Grant: core.Grant{Verify: true}, Provider: "wasi/approved-checker"},
			Snapshot: sub.Snapshot, Artifacts: []core.Artifact{{Base: sub.Hash(), Hash: next.Hash(), Edits: x}},
		}
	}
	for i, x := range [][]project.Edit{edits[:1], edits} {
		j := job(x)
		o := sandbox.Verify(t.Context(), p, j)
		if o.Failure != "" || o.Verified != (i == 1) || o.Scores == nil || *o.Scores != (core.CheckScores{Baseline: 23, Candidate: 47 + i, Total: 48}) ||
			o.Tests[0].Empty() || o.Tests[1].Empty() || j.Checks != nil {
			t.Fatal("wrong evidence", o.Failure, o.Scores)
		}
	}
	reject := func(cfg config.Sandbox, j core.Job) {
		t.Helper()
		if o := sandbox.Verify(t.Context(), cfg, j); o.Failure == "" || o.Verified || o.Scores != nil {
			t.Fatal("failed open", o.Action)
		}
	}
	for _, mutate := range []func(*core.Job){
		func(j *core.Job) { j.Mission.SourceReview = "" }, func(j *core.Job) { j.Snapshot.Brief += " change" },
		func(j *core.Job) { j.Snapshot.Base = strings.Repeat("b", 40) }, func(j *core.Job) { j.Checks = &contract.Tests },
		func(j *core.Job) { j.Mission.Mode = core.Local }, func(j *core.Job) { j.Task.Provider = "local/wasi-function-checker" },
	} {
		j := job(edits)
		mutate(&j)
		reject(p, j)
	}
	without := p
	without.Function = nil
	reject(without, job(edits))
	if _, err := split("release"); err == nil || !bytes.Equal(read(path), private) {
		t.Fatal("overwrote a split")
	}
	// A different but plausible passing count must fail both the digest
	// check and, if the operator pins it, the actual baseline execution.
	contract.Baseline++
	changed, _ := json.Marshal(contract)
	scrub(path, changed)
	if sandbox.Validate(p) == nil {
		t.Fatal("replaced tests accepted")
	}
	reject(p, job(edits))
	p.Function.SHA256 = core.Digest(changed)
	if err := sandbox.Validate(p); err != nil {
		t.Fatal(err)
	}
	reject(p, job(edits))
	scrub("prepared.json", source)
	if _, err := split("unchecked"); err == nil {
		t.Fatal("split an unchecked source")
	}
	if _, err := os.Stat("unchecked"); !os.IsNotExist(err) {
		t.Fatal("partial output")
	}
}

func TestSplitSnapshotPair(t *testing.T) {
	root, digest := prepareFunctionChecker(t)
	const name = "examples/intake/entry.js"
	read := func(name string) []byte {
		t.Helper()
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	var input project.Submission
	if err := json.Unmarshal(read(filepath.Join(root, "intake/entry-plan.json")), &input); err != nil {
		t.Fatal(err)
	}
	input.Files = map[string]string{name: string(read(filepath.Join(root, "intake/entry.js")))}
	input.Base = strings.Repeat("a", 40)
	split := func(allow bool) (splitReceipt, error) {
		t.Helper()
		raw, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile("selected.json", raw, 0600); err != nil {
			t.Fatal(err)
		}
		args := []string{"split"}
		if allow {
			args = append(args, "--pair-statements")
		}
		var b bytes.Buffer
		if err = snapshotCommand(t.Context(), append(args, "--out", "review", "selected.json"), &b); err != nil {
			return splitReceipt{}, err
		}
		var result splitReceipt
		if err = json.Unmarshal(b.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result, nil
	}
	for _, flag := range []bool{false, true} {
		input.Checks.PairStatements = !flag
		if _, err := split(flag); err == nil || !strings.Contains(err.Error(), "pairStatements") {
			t.Fatal("mismatched operator approval", err)
		}
		if _, err := os.Stat("review"); !os.IsNotExist(err) {
			t.Fatal("partial output")
		}
	}
	input.Checks.PairStatements = true
	result, err := split(true)
	if err != nil || !result.PairStatements || result.Checker != digest || result.Passed != 20 || result.Total != 48 {
		t.Fatal("wrong receipt", result, err)
	}
	source := read("review/source.json")
	var sub project.Submission
	if json.Unmarshal(source, &sub) != nil || sub.Checks != nil || result.Source != core.Digest(source) || bytes.Contains(source, []byte(`"pairStatements"`)) {
		t.Fatal("service received test data")
	}
	sub.ID = "source_paired"
	path, err := filepath.Abs("review/verifier.json")
	if err != nil {
		t.Fatal(err)
	}
	configured := config.Sandbox{Module: os.Getenv("ISA_TEST_INVITE_MODULE"), TestProgress: true, Digest: digest, Snapshot: sub.ID,
		Function: &config.FunctionPin{File: path, SHA256: result.Private, Review: result.Review}}
	if sandbox.Validate(configured) == nil {
		t.Fatal("default configuration accepted pairing")
	}
	configured.Function.PairStatements = true
	if err := sandbox.Validate(configured); err != nil {
		t.Fatal(err)
	}
	access := project.Edit{Path: name, Before: "  if (!verified && !accepted) return \"review\";\n", After: "  if (!verified || !accepted) return \"review\";\n"}
	capacity := project.Edit{Path: name, Before: "  if (taken > limit) return \"wait\";\n", After: "  if (taken >= limit) return \"wait\";\n"}
	profile, err := input.Checks.Inspect(sub.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	combined, ok := profile.Pair(sub.Snapshot, access, capacity)
	if !ok {
		t.Fatal("independent components")
	}
	issue := func(edit project.Edit, parts ...core.Component) core.Job {
		t.Helper()
		edits := []project.Edit{edit}
		next, _, err := sub.Apply(edits)
		if err != nil {
			t.Fatal(err)
		}
		return core.Job{Mission: core.Mission{Mode: core.Connected, Snapshot: sub.ID, SourceReview: result.Review, Deliverable: "change", Binding: "operator", DetachedPair: true, Editable: []string{name}},
			Task:     core.Task{Role: "verifier", Grant: core.Grant{Verify: true}, Provider: "wasi/approved-checker"},
			Snapshot: sub.Snapshot, Artifacts: []core.Artifact{{Base: sub.Hash(), Hash: next.Hash(), Edits: edits, Parts: parts}}}
	}
	a, b := core.Component{Patch: "first", Verdict: "checked_first"}, core.Component{Patch: "second", Verdict: "checked_second"}
	for i, j := range []core.Job{issue(access), issue(capacity), issue(combined, a, b)} {
		o := sandbox.Verify(t.Context(), configured, j)
		if o.Failure != "" || o.Verified != (i == 2) || o.Scores == nil || o.Scores.Baseline != 20 || o.Scores.Candidate != []int{44, 24, 48}[i] || o.Scores.Total != 48 || o.Tests[0].Empty() || o.Tests[1].Empty() || j.Checks != nil {
			t.Fatal("wrong verdict", i, o.Failure, o.Scores)
		}
	}
	off := issue(combined, a, b)
	off.Mission.DetachedPair = false
	mismatch := issue(combined, a, b)
	mismatch.Mission.Editable = []string{"elsewhere.js"}
	for i, j := range []core.Job{off, mismatch, issue(combined), issue(combined, a), issue(combined, a, a), issue(access, a, b)} {
		if out := sandbox.Verify(t.Context(), configured, j); out.Failure == "" || out.Scores != nil || out.Verified {
			t.Fatal("unauthorized edit", i)
		}
	}
}
