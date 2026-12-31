package providers

import (
	"slices"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
)

func proposedEdits(code string) []string {
	var result []string
	retryProposals(strings.SplitAfter(code, "\n"), "compute", "Use ten units per sheet.", func(_ int, text string) { result = append(result, text) })
	return result
}
func TestProposeSmallEdits(t *testing.T) {
	for _, tc := range []struct {
		line, want string
	}{
		{`if (b) return "C";`, `if (c) return "C";`},
		{`if (a && b) return 'B';`, `if (b) return 'B';`},
		{`if (a || b) return "A";`, `if (a) return "A";`},
		{`return c + " | " + a;`, `return a + " | " + c;`},
		{`return Math.min(0, c - a);`, `return Math.max(0, c - a);`},
		{"let total = a*b+c;", "let total = a * b - c;"},
		{"const sum = a - b;", "const sum = a + b;"},
		{"return a+b-c;", "return a * b - c;"},
		{"return Math.max(10, a);", "return Math.min(10, a);"},
		{"return Math.min(b,a);", "return Math.max(b,a);"},
		{"if (!a || b >= c) return true;", "if (!a && b >= c) return true;"},
		{"return b && !a;", "return b || !a;"},
		{"return c + ' :: ' + a;", "return a + ' :: ' + c;"},
		{"const n = Math.round(a / b);\nreturn Math.min(n, c);", "return Math.max(n, c);"},
		{"const n = Math.ceil(a / b);", "const n = Math.ceil(10 * a / b);"},
		{"return Math.round(b/a)*c;", "return Math.floor(b/a)*c;"},
	} {
		for _, end := range []string{"", "\n", "\r\n"} {
			got := proposedEdits("function compute(a,b,c) {\n" + tc.line + "\n}" + end)
			if !slices.Contains(got, tc.want) {
				t.Fatalf("%s wanted %s, have %q", tc.line, tc.want, got)
			}
			for _, s := range got {
				if !project.LocalStatement(s) {
					t.Fatal("ineligible", s)
				}
			}
		}
	}
	for _, line := range []string{
		`if (other) return "A";`, `if (b) return "unknown";`, `if (a) return 'A';`,
		`if (!a) return 'B';`, `if (b()) return 'A';`, `if (c || global) return 'C';`,
		`return Math.max(0, a - z);`, `return Math.min(0, a - call());`,
		"return a*b.x;", "return a * z;", "return a + b();", "return Math.log(a / b);", "return Math.max(a,run());",
		"return Math.ceil(z/b)*c;", "return Math.round(a/b)*z;", "return Math.floor(a/z);",
		"if (b || a > global) return false;", "return a && b.c;", "return a && b && c;",
		"return a + 'a' + b;", "return a+' // '+z;", "return a+b; next();", "return a+b; // note",
		"const n = call();\nreturn n - b;", "const m = x().foo;\nreturn m + a;", "/*\nreturn a + b;\n*/",
		"return a + b;\nreturn a + b;\n} \nfunction other(a,b) {",
	} {
		if got := proposedEdits("function compute(a,b,c) {\n" + line + "\n}\n"); len(got) != 0 {
			t.Errorf("%s unexpected %q", line, got)
		}
	}
	for _, header := range []string{"function compute(a,b,Math) {", "function wrong(a,b) {", "function compute(a,a,b) {"} {
		if got := proposedEdits(header + "\nreturn a+b;\n}\n"); len(got) != 0 {
			t.Fatal(header, got)
		}
	}
}
func blockedBuilder() core.Job {
	j := deviceJob()
	const path = "src/adjust.js"
	const src = "function adjust(amt, used) {\n  const rem = amt + used;\n  return rem;\n}\n"
	j.Snapshot.ID, j.Mission.Snapshot = "compute", "compute"
	j.Snapshot.Files = map[string]string{path: src}
	j.Mission.Checks = &project.CheckInfo{Count: 7, Path: path, Function: "adjust", Digest: "opaque"}
	j.Snapshot.Brief = "Calculate remaining quantity."
	supplyRead(&j, path, src)
	j.Task.Failures = 2
	return j
}
func TestProposalAuthority(t *testing.T) {
	j := blockedBuilder()
	const want = "const rem = amt - used;"
	options := repairOptions(j)
	if len(options) != 2 || options[0].Replacement != want || options[0].Line != 2 {
		t.Fatal(options)
	}
	raw, _, err := devicePrompt(j)
	if err != nil || !strings.Contains(string(raw), want) {
		t.Fatal("missing bounded option", err)
	}
	j.Artifacts = []core.Artifact{{Kind: "patch", Edits: []project.Edit{{Path: j.Mission.Checks.Path, Before: "  const rem = amt + used;\n", After: "  const rem=amt-used;\n"}}}}
	if other := repairOptions(j); len(other) != 1 || other[0].Replacement != options[1].Replacement || other[0].Option != 1 {
		t.Fatal("same proposal", other)
	}
	for n, change := range []func(*core.Job){
		func(j *core.Job) { j.Task.Failures = 1 },
		func(j *core.Job) { j.Task.Role = "lead" },
		func(j *core.Job) { j.Task.Grant.Read = false },
		func(j *core.Job) { j.Task.Grant.Edit = false },
		func(j *core.Job) { j.Task.Grant.Target = "src/other.js" },
		func(j *core.Job) { j.Task.History = nil },
		func(j *core.Job) { j.Task.Reads[0].Digest = "other" },
		func(j *core.Job) { j.Mission.RequireCheck = true },
		func(j *core.Job) { j.Mission.Mode = core.Connected },
		func(j *core.Job) { j.Mission.Publish = true },
		func(j *core.Job) { j.Mission.LocalModel = "another" },
		func(j *core.Job) { j.Checks = &project.FunctionChecks{} },
		func(j *core.Job) { j.Mission.Helpers = []project.FunctionTarget{{Path: "src/other.js"}} },
		func(j *core.Job) { j.Snapshot.Files[j.Mission.Checks.Path] += "\n" },
	} {
		j := blockedBuilder()
		change(&j)
		if got := repairOptions(j); len(got) != 0 {
			t.Fatal(n, got)
		}
	}
}
