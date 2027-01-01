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

func TestIsolatedFunctionChecker(t *testing.T) {
	module := os.Getenv("ISA_TEST_INVITE_MODULE")
	if module == "" || testing.Short() {
		t.Skip("use make checker")
	}
	wasm, err := os.ReadFile(module)
	if err != nil {
		t.Fatal(err)
	}
	profile := config.Sandbox{Module: module, TestProgress: true, Digest: core.Digest(wasm), Snapshot: "src_setup"}
	sample, err := os.ReadFile("../../examples/setup.json")
	if err != nil {
		t.Fatal(err)
	}
	build := func(data []byte, before, after string) core.Job {
		t.Helper()
		var s project.Submission
		if err := json.Unmarshal(data, &s); err != nil {
			t.Fatal(err)
		}
		s.ID = profile.Snapshot
		info, err := s.Checks.Inspect(s.Snapshot)
		if err != nil {
			t.Fatal(err)
		}
		edits := []project.Edit{{Path: info.Path, Before: before, After: after}}
		next, _, err := s.Apply(edits)
		if err != nil {
			t.Fatal(err)
		}
		return core.Job{
			Mission:  core.Mission{LocalModel: core.DeviceModel, Mode: core.Local, Snapshot: s.ID, Deliverable: "change", Checks: &info},
			Task:     core.Task{Role: "verifier", Grant: core.Grant{Verify: true}, Provider: "local/wasi-function-checker"},
			Snapshot: s.Snapshot, Checks: s.Checks, Artifacts: []core.Artifact{{Base: s.Hash(), Hash: next.Hash(), Edits: edits}},
		}
	}
	before := "  if (completed <= required) return \"continue\";\n"
	after := strings.Replace(before, "<=", "<", 1)
	for _, tc := range []struct {
		name, line string
		pass       bool
	}{
		{"boundary", after, true},
		{"lost-before-step", "", false},
		{"exception", "  return missingMethod();\n", false},
		{"non-scalar", "  return {value:'continue'};\n", false},
		{"syntax", "  return (;\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			j := build(sample, before, tc.line)
			r := Verify(t.Context(), profile, j)
			if r.Failure != "" || r.Action.Kind != "verdict" || r.Verified != tc.pass {
				t.Fatal(r)
			}
			if tc.pass && (!strings.Contains(r.Action.Text, "Baseline 46/54 · Candidate 54/54") || r.Tests[0].Empty() || r.Tests[1].Empty()) {
				t.Fatal(r)
			}
		})
	}
	for i, alter := range []func(*core.Job){
		func(j *core.Job) { j.Mission.Checks = nil },
		func(j *core.Job) { j.Checks = nil },
		func(j *core.Job) { j.Checks.Cases = j.Checks.Cases[1:] },
		func(j *core.Job) { j.Checks.Cases[0].Expect.Value = "ready" },
		func(j *core.Job) { j.Mission.Mode = core.Connected },
		func(j *core.Job) { j.Task.Provider = "local/wasi-invite-checker" },
		func(j *core.Job) { j.Mission.Publish = true },
		func(j *core.Job) { j.Mission.Snapshot = "src_other" },
		func(j *core.Job) { j.Artifacts[0].Hash = "different" },
	} {
		j := build(sample, before, after)
		alter(&j)
		if r := Verify(t.Context(), profile, j); r.Verified || r.Failure == "" || r.Action.Kind != "" || !r.Tests[0].Empty() || !r.Tests[1].Empty() {
			t.Fatalf("mutation %d accepted: %+v", i, r)
		}
	}
	t.Run("named-export", func(t *testing.T) {
		var fixture project.Submission
		if err := json.Unmarshal(sample, &fixture); err != nil {
			t.Fatal(err)
		}
		file := fixture.Checks.Path
		source := "export " + strings.Replace(fixture.Files[file], "{\n", "{\n  if (this !== undefined || typeof globalThis.setupStatus !== 'undefined') return 'leaked';\n", 1)
		check := func(src string) core.Outcome {
			fixture.Files[file] = src
			raw, err := json.Marshal(fixture)
			if err != nil {
				t.Fatal(err)
			}
			j := build(raw, before, after)
			if j.Snapshot.Files[file] != src {
				t.Fatal("source changed")
			}
			return Verify(t.Context(), profile, j)
		}
		good := check(source)
		if !good.Verified || !strings.Contains(good.Action.Text, "Baseline 46/54 · Candidate 54/54") {
			t.Fatal(good)
		}
		for _, invalid := range []string{"\nlet another = 1;", "\nfunction second() {}", "\nexport function second() {}", "\nthrow new Error('test');"} {
			if r := check(source + invalid); r.Verified {
				t.Fatal("accepted additional module body", invalid)
			}
		}
		j := build(sample, before, after)
		j.Checks = nil
		j.Artifacts = nil
		j.Snapshot.Files[file] = source
		j.Task = core.Task{Role: "builder", Grant: core.Grant{Read: true, Edit: true}, Provider: "local/" + core.DeviceModel}
		if result := SampleFunction(t.Context(), profile, j, file); !strings.Contains(result, "(4,4) → \"continue\"") {
			t.Fatal(result)
		}
	})
	t.Run("samples", func(t *testing.T) {
		job := func(src string) core.Job {
			v := build(sample, before, after)
			v.Checks = nil
			v.Artifacts = nil
			v.Task = core.Task{Role: "builder", Grant: core.Grant{Read: true, Edit: true}, Provider: "local/" + core.DeviceModel}
			if src != "" {
				v.Snapshot.Files[v.Mission.Checks.Path] = src
			}
			v.Snapshot.Files["other.txt"] = "off-limits-marker"
			return v
		}
		inspect := func(j core.Job) string { return SampleFunction(t.Context(), profile, j, j.Mission.Checks.Path) }
		j := job("")
		got := inspect(j)
		for _, want := range []string{"setupStatus", "(4,4) → \"continue\"", "(7,10) → \"continue\"", "(-1,2) → \"invalid\""} {
			if !strings.Contains(got, want) {
				t.Fatal(want, got)
			}
		}
		if strings.Contains(got, "off-limits-marker") {
			t.Fatal(got)
		}
		for i, alter := range []func(*core.Job){
			func(j *core.Job) { j.Mission.Publish = true },
			func(j *core.Job) { j.Snapshot.ID = "other" },
			func(j *core.Job) { j.Task.Role = "lead" },
			func(j *core.Job) { j.Task.Grant.Read = false },
			func(j *core.Job) { j.Task.Grant.Edit = false },
			func(j *core.Job) { j.Task.Provider = "other" },
			func(j *core.Job) { j.Checks = &project.FunctionChecks{} },
			func(j *core.Job) { j.Mission.Checks.Path = "other.txt" },
		} {
			j := job("")
			alter(&j)
			if got := inspect(j); got != "" {
				t.Fatalf("bad observation %d: %s", i, got)
			}
		}
		for _, expr := range []string{"{toString(){return 'object-leak'}}", "(()=>{throw 'thrown-leak'})()", "String(require('fs'))", "null", "Infinity", "missing()", "'x'.repeat(49)", "undefined"} {
			v := job("function setupStatus(a, b) {return " + expr + ";}")
			if view := inspect(v); view != "" {
				t.Fatalf("disclosed unexpected output %s", view)
			}
		}
		for expr, want := range map[string]string{"a===b": "(4,4) → true", "a/b": "(3,4) → 0.75", "a+String(b)": "(\"Example\",true) → \"Exampletrue\""} {
			v := job("function setupStatus(a, b) {return " + expr + ";}")
			if view := inspect(v); !strings.Contains(view, want) {
				t.Fatal(expr, view)
			}
		}
		profile.Digest = "wrong"
		if inspect(j) != "" {
			t.Fatal("unapproved module")
		}
		profile.Digest = core.Digest(wasm)
	})
	// Scalar equality is type-sensitive. Each independent VM starts with no
	// side effect from prior examples. Return values stay inside the guest.
	other := []byte(`{"name":"typed","brief":"preserve scalar inputs","files":{"f.js":"let called = false;\nfunction pass(x) {\n  if (called) return true;\n  called = true;\n  return String(x);\n}\n"},"checks":{"path":"f.js","function":"pass","cases":[{"args":["private-fixture-marker"],"expect":"private-fixture-marker"},{"args":[6],"expect":6},{"args":[false],"expect":false},{"args":[-9007199254740991],"expect":-9007199254740991},{"args":["東京"],"expect":"東京"}]}}`)
	j := build(other, "  return String(x);\n", "  return x;\n")
	r := Verify(t.Context(), profile, j)
	if !r.Verified || !strings.Contains(r.Action.Text, "Baseline 2/5 · Candidate 5/5") || strings.Contains(r.Action.Text, "private-fixture-marker") {
		t.Fatal(r)
	}
}
