package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
)

func prepareFunctionChecker(t *testing.T) (string, string) {
	t.Helper()
	module := os.Getenv("ISA_TEST_INVITE_MODULE")
	if module == "" || testing.Short() {
		t.Skip("use make checker")
	}
	root, err := filepath.Abs("../../examples")
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	wasm, err := os.ReadFile(module)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(".local/inference", 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(".local/inference/invitecheck.wasm", wasm, 0600); err != nil {
		t.Fatal(err)
	}
	return root, core.Digest(wasm)
}

func TestEvaluateFunction(t *testing.T) {
	root, checker := prepareFunctionChecker(t)
	for _, tt := range []struct{ source, old, fix string }{
		{"setup", "completed <= required", "completed < required"},
		{"product-checks/progress", "Math.round(done / total)", "Math.round(100 * done / total)"},
		{"product-checks/seats", "limit - active", "limit - active - pending"},
		{"product-checks/titles", "if (isPublished)", "if (!isPublished)"},
	} {
		t.Run(tt.source, func(t *testing.T) {
			file := filepath.Join(root, tt.source+".json")
			var in project.Submission
			b, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if err = json.Unmarshal(b, &in); err != nil {
				t.Fatal(err)
			}
			var e project.Edit
			for _, line := range strings.SplitAfter(in.Files[in.Checks.Path], "\n") {
				if strings.Contains(line, tt.old) {
					e = project.Edit{Path: in.Checks.Path, Before: line, After: strings.Replace(line, tt.old, tt.fix, 1)}
				}
			}
			next, diff, err := in.Apply([]project.Edit{e})
			if err != nil {
				t.Fatal(err)
			}
			var output bytes.Buffer
			check := func(body string) error {
				t.Helper()
				output.Reset()
				if err := os.WriteFile("candidate.patch", []byte(body), 0600); err != nil {
					t.Fatal(err)
				}
				return evaluate(t.Context(), []string{file, "candidate.patch"}, &output)
			}
			if err := check(diff); err != nil {
				t.Fatal(err, output.String())
			}
			var row struct {
				Verified                        bool
				Base, Candidate, Patch, Checker string
				Checks                          project.CheckInfo
			}
			if err := json.Unmarshal(output.Bytes(), &row); err != nil || !row.Verified || row.Base != in.Hash() || row.Candidate != next.Hash() ||
				row.Patch != core.Digest([]byte(diff)) || row.Checker != checker || row.Checks.Count != len(in.Checks.Cases) {
				t.Fatal(err, row)
			}
			if err := check(diff + diff); err == nil || output.Len() != 0 {
				t.Fatal("extra patch content accepted")
			}
			if tt.source == "setup" {
				exerciseOfflineBatch(t, b, diff, checker)
				exerciseOfflineHoldout(t, file, diff)
				if err := check(strings.Replace(diff, "completed < required", "completed > required", 1)); err == nil || !strings.Contains(output.String(), `"verified":false`) {
					t.Fatal("wrong result for a regression", err, output.String())
				}
			}
			t.Log("verified", row.Checks.Function, row.Checks.Count)
		})
	}
}

func TestEvaluateCompiled(t *testing.T) {
	root, digest := prepareFunctionChecker(t)
	file := filepath.Join(root, "setup.json")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var sub project.Submission
	if err := json.Unmarshal(raw, &sub); err != nil {
		t.Fatal(err)
	}
	next, patch, err := sub.Apply([]project.Edit{{Path: sub.Checks.Path, Before: "completed <= required", After: "completed < required"}})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile("candidate.patch", []byte(patch), 0600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	extra := saveHoldout(t, privateChecks)
	args := []string{"--compiled", "--holdout", extra, file, "candidate.patch"}
	if err := evaluate(t.Context(), args, &out); err != nil {
		t.Fatal(err)
	}
	var r checkReceipt
	if err := json.Unmarshal(out.Bytes(), &r); err != nil || r.Mode != "offline" || r.Base != sub.Hash() ||
		r.Candidate != next.Hash() || r.Patch != core.Digest([]byte(patch)) || r.Checker != digest ||
		!r.Verified || r.Scores == nil || r.Scores.Total != 54 || r.Scores.Candidate != 54 ||
		r.Scores.Baseline >= r.Scores.Candidate || r.Holdout == nil || r.Holdout.Passed == nil ||
		!*r.Holdout.Passed || r.Holdout.SHA256 != core.Digest([]byte(privateChecks)) ||
		r.Holdout.Total != 5 || strings.Contains(out.String(), `"args"`) {
		t.Fatal("invalid compiled review", err)
	}
	out.Reset()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := evaluate(ctx, args, &out); !errors.Is(err, context.Canceled) || out.Len() != 0 {
		t.Fatal("canceled review produced a result", err)
	}
	for _, bad := range [][]string{{"--compiled", "--batch", "cases"}, {"--batch", "--compiled", "cases"}} {
		if err := evaluate(t.Context(), bad, &out); err == nil || out.Len() != 0 {
			t.Fatal("combined single and batch forms")
		}
	}
}
