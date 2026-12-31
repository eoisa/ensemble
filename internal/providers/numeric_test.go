package providers

import (
	"slices"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
)

func TestNumericChoices(t *testing.T) {
	args := []string{"n", "d", "limit"}
	for _, tc := range []struct {
		line string
		want []string
	}{
		{"return Math.ceil(n / d);", []string{"return Math.floor(n / d);", "return Math.round(n / d);"}},
		{"return Math.floor(n / d);", []string{"return Math.ceil(n / d);", "return Math.round(n / d);"}},
		{"return Math.round(n/d);", []string{"return Math.ceil(n/d);", "return Math.floor(n/d);"}},
		{"return Math.min(20, n + d - 1);", []string{"return Math.min(20, n + d);"}},
		{"return Math.max(0, d - n + 1);", []string{"return Math.max(0, d - n);"}},
		{"return Math.min(7,limit - n + d);", []string{"return Math.min(7,limit - n - d);", "return Math.min(7,limit + n + d);"}},
		{"return d-1;", []string{"return d;"}},
		{"return n * 25 >= limit * 23;", []string{"return n * 25 > limit * 23;"}},
		{"return n*8<d*7;", []string{"return n*8<=d*7;"}},
	} {
		if got := numericChoices(tc.line, args); !slices.Equal(got, tc.want) {
			t.Fatalf("%s: %q", tc.line, got)
		}
	}
	for _, s := range []string{"return Math.ceil(n/x);", "return Math.ceil(call(n)/d);", "return Math.ceil(n/d); // result",
		"return Math.ceil(1/d);", "return Math.cos(n / d);", "let z = Math.round(n / d);", "return Math.floor(n / 2);",
		"return Math.min(0,n - 1;", "return n - 1);", "return obj.n - 1;", "return n - 11;", "return n + d + limit - 1;",
		"return n * 8 < z * 7;", "return n * 8 === d * 7;", "return n * 8 < d * 7; call();", "return 'n * 8 < d * 7';"} {
		if got := numericChoices(s, args); len(got) != 0 {
			t.Fatal(s, got)
		}
	}
}

func failedCalculation() core.Job {
	j := deviceJob()
	const path = "src/size.js"
	const line = "  return Math.round(count / batch);\n"
	const src = "function size(count, batch) {\n" + line + "}\n"
	j.Mission.Snapshot, j.Snapshot.ID = "example", "example"
	j.Mission.ID = "mission"
	j.Mission.Revision = 2
	j.Mission.Checks = &project.CheckInfo{Count: 6, Path: path, Function: "size", Digest: "opaque"}
	j.Snapshot.Files = map[string]string{path: src}
	supplyRead(&j, path, src)
	before := j.Snapshot.Hash()
	j.Artifacts = []core.Artifact{
		{ID: "first", Kind: "patch", Mission: "mission", Revision: 2, Author: "builder", Base: before, Hash: "candidate", Edits: []project.Edit{
			{Path: path, Before: line, After: "  return Math.floor(count/batch);\n"},
		}},
		{ID: "score", Kind: "verdict", Mission: "mission", Revision: 2, Author: "verifier", Verifies: "first", Base: before, Hash: "candidate",
			Scores: &core.CheckScores{Baseline: 3, Candidate: 2, Total: 6}},
	}
	return j
}

func TestCheckedArithmetic(t *testing.T) {
	j := failedCalculation()
	const wanted = "return Math.ceil(count / batch);"
	choices := repairOptions(j)
	if len(choices) != 1 || choices[0].Replacement != wanted || choices[0].Line != 2 {
		t.Fatal("incorrect or repeated alternative", choices)
	}
	prompt, _, err := devicePrompt(j)
	if err != nil || !strings.Contains(string(prompt), wanted) {
		t.Fatal("missing option", err)
	}
	for i, change := range []func(*core.Job){
		func(j *core.Job) { j.Task.Grant.Read = false },
		func(j *core.Job) { j.Task.Grant.Edit = false },
		func(j *core.Job) { j.Task.Grant.Target = "src/another.js" },
		func(j *core.Job) { j.Task.Role = "lead" },
		func(j *core.Job) { j.Task.History = nil },
		func(j *core.Job) { j.Task.Reads[0].Digest = "other" },
		func(j *core.Job) { j.Mission.Publish = true },
		func(j *core.Job) { j.Mission.Revision++ },
		func(j *core.Job) { j.Mission.Checks.Count++ },
		func(j *core.Job) { j.Artifacts = j.Artifacts[:1] },
		func(j *core.Job) { j.Artifacts[1].Author = "builder" },
		func(j *core.Job) { j.Artifacts[1].Mission = "another" },
		func(j *core.Job) { j.Artifacts[1].Passed = true },
		func(j *core.Job) { j.Artifacts[1].Verifies = "different" },
		func(j *core.Job) { j.Artifacts[1].Scores = nil },
		func(j *core.Job) { j.Artifacts[1].Hash = "different" },
		func(j *core.Job) { j.Artifacts[0].Base = "different" },
		func(j *core.Job) { j.Artifacts[0].Edits[0].Path = "another.js" },
		func(j *core.Job) { j.Artifacts[0].Edits[0].Before = "  return something;\n" },
		func(j *core.Job) { j.Artifacts[0].Kind = "finding" },
		func(j *core.Job) { j.Artifacts[0].Revision++ },
	} {
		j := failedCalculation()
		change(&j)
		if got := repairOptions(j); len(got) != 0 {
			t.Fatal(i, got)
		}
	}
}

func TestRepairInputMenuMatchesDeviceRequest(t *testing.T) {
	j := failedCalculation()
	capture := func(j core.Job, statement string) {
		t.Helper()
		body, _, err := devicePrompt(j)
		if err != nil {
			t.Fatal(err)
		}
		var got []core.RepairInput
		if !approveBody(j, body, func(req *core.ModelRequest) error {
			got = req.Repairs
			if len(req.Files) != 1 || req.Files[0].Bytes < len(statement) {
				t.Fatal("repair without source bytes")
			}
			return nil
		}) {
			t.Fatal("request denied")
		}
		if len(got) != 1 || got[0].Path != j.Mission.Checks.Path || got[0].Line != 2 || got[0].Bytes != len(statement) || got[0].Digest != core.Digest([]byte(statement)) {
			t.Fatal("incorrect repair choice receipt", got)
		}
	}
	capture(j, "return Math.ceil(count / batch);")
	path := j.Mission.Checks.Path
	const before = "  if (count < batch) return 1;\n"
	const src = "function size(count, batch) {\n" + before + "  return 3;\n}\n"
	j.Snapshot.Files[path] = src
	supplyRead(&j, path, src)
	j.Artifacts[0].Edits = []project.Edit{{Path: path, Before: before, After: "  return 0;\n"}}
	j.Artifacts[0].Base = j.Snapshot.Hash()
	j.Artifacts[1].Base = j.Snapshot.Hash()
	capture(j, "  if (count <= batch) return 1;")
}

func TestFinalRetryOnlyAfterRejections(t *testing.T) {
	j := failedCalculation()
	j.Artifacts = nil
	j.Task.Failures = 1
	if len(repairOptions(j)) != 0 {
		t.Fatal("premature fallback")
	}
	j.Task.Failures = 2
	if got := repairOptions(j); len(got) != 2 || got[0].Line != 2 {
		t.Fatal("missing bounded alternatives", got)
	}
	j.Task.Reads = nil
	if len(repairOptions(j)) != 0 {
		t.Fatal("used unread arithmetic")
	}
}
