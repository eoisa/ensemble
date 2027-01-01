package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
)

func TestOfflineBatchBounds(t *testing.T) {
	for _, line := range []string{"", `{}`, `{"source":"file.json","patch":"a"}`, `{"source":{},"patch":""}`,
		`{"source":{},"patch":"one","patch":"two"}`, `{"source":{},"patch":"one","Path":"unexpected"}`,
		`{"source":{"path":"name","PATH":"other"},"patch":"one"}`, `{"source":{},"patch":"one"}{}`,
		`{"source":{},"patch":"` + strings.Repeat("x", (128<<10)+1) + `"}`} {
		if _, _, err := decodeOfflineCase([]byte(line)); err == nil {
			t.Fatal("unbounded or ambiguous record")
		}
	}
	t.Chdir(t.TempDir())
	if err := os.WriteFile("many", bytes.Repeat([]byte("{}\n"), maxOfflineCases+1), 0600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := evaluate(t.Context(), []string{"--batch", "many"}, &out); err == nil || !strings.Contains(err.Error(), "512") || out.Len() != 0 {
		t.Fatal("did not reject too many before opening checker", err)
	}
}

func exerciseOfflineBatch(t *testing.T, data []byte, diff, checker string) {
	t.Helper()
	var first project.Submission
	if err := json.Unmarshal(data, &first); err != nil {
		t.Fatal(err)
	}
	// The ordinary CLI uses a separate interpreter. Require complete
	// receipt equivalence, including a regression between two successes.
	good, _, err := verifyOffline(t.Context(), first, diff, nil)
	if err != nil || !good.Verified || good.Checker != checker {
		t.Fatal("positive control", err)
	}
	wrong := strings.Replace(diff, "completed < required", "completed > required", 1)
	negative, _, err := verifyOffline(t.Context(), first, wrong, nil)
	if err != nil || negative.Verified {
		t.Fatal("negative control", err)
	}
	encode := func(patch string) string {
		b, err := json.Marshal(struct {
			Source json.RawMessage `json:"source"`
			Patch  string          `json:"patch"`
		}{data, patch})
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	var out bytes.Buffer
	run := func(body string) error {
		out.Reset()
		if err := os.WriteFile("cases.ndjson", []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		return evaluate(t.Context(), []string{"--batch", "cases.ndjson"}, &out)
	}
	a, b := encode(diff), encode(wrong)
	raw := a + "\n" + b + "\n" + a + "\n"
	if err := run(raw); err == nil {
		t.Fatal("success despite a rejected change")
	}
	var report batchResult
	if err := json.Unmarshal(out.Bytes(), &report); err != nil || report.Input != core.Digest([]byte(raw)) ||
		report.Verified != 2 || !reflect.DeepEqual(report.Grades, []checkReceipt{good, negative, good}) {
		t.Fatal("independent result differs", err, report.Verified, len(report.Grades))
	}
	if err := run(a); err != nil {
		t.Fatal("valid final row", err)
	}
	if err := run(a + "\n" + encode(diff+diff)); err == nil || out.Len() != 0 {
		t.Fatal("published partial grade")
	}
	if err := run(a + "\n\n" + b); err == nil || out.Len() != 0 {
		t.Fatal("skipped blank line")
	}
}

func TestTrialChecker(t *testing.T) {
	root, digest := prepareFunctionChecker(t)
	data, err := os.ReadFile(filepath.Join(root, "setup.json"))
	if err != nil {
		t.Fatal(err)
	}
	var src project.Submission
	if err = json.Unmarshal(data, &src); err != nil {
		t.Fatal(err)
	}
	_, fix, err := src.Apply([]project.Edit{{Path: src.Checks.Path, Before: "completed <= required", After: "completed < required"}})
	if err != nil {
		t.Fatal(err)
	}
	broken := strings.Replace(fix, "completed < required", "completed > required", 1)
	ctx := t.Context()
	small, err := openTrialChecker(ctx, 3)
	if err != nil || small != nil {
		t.Fatal("compiled a small trial", err)
	}
	small.close()
	b, err := openTrialChecker(ctx, 4)
	if err != nil || b == nil || b.pinned.Digest != digest {
		t.Fatal("trial checkout", err)
	}
	defer b.close()
	h, err := holdoutForInput(ctx, saveHoldout(t, failChecks()), data, b.pinned.Digest, b)
	if err != nil {
		t.Fatal(err)
	}
	var good checkReceipt
	for i, patch := range []string{fix, broken, fix} {
		r, edits, err := verifyOffline(ctx, src, patch, b)
		if err != nil || r.Verified != (i != 1) || r.Checker != digest {
			t.Fatal("unexpected grade", i, err)
		}
		if i == 0 {
			rejected, err := h.grade(ctx, src.Snapshot, edits, r)
			if err != nil || rejected == nil || rejected.Passed == nil || *rejected.Passed || rejected.Total != 5 {
				t.Fatal("unexpected acceptance of private regression", err)
			}
			good = r
		}
		if i == 2 && !reflect.DeepEqual(r, good) {
			t.Fatal("cross-case contamination")
		}
	}
	altered := b.pinned
	altered.Module += ".moved"
	if _, _, err := b.baseline(ctx, altered); err == nil {
		t.Fatal("changed module path")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, err := b.baseline(canceled, b.pinned); err != context.Canceled {
		t.Fatal("ignored cancellation", err)
	}
	old, err := os.ReadFile(b.pinned.Module)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(b.pinned.Module, []byte("replaced"), 0600); err != nil {
		t.Fatal(err)
	}
	reject := func() {
		t.Helper()
		if _, err := h.scores(ctx, src.Snapshot); err == nil {
			t.Fatal("stale owner checker")
		}
		if _, _, err := verifyOffline(ctx, src, fix, b); err == nil {
			t.Fatal("stale offline checker")
		}
	}
	reject()
	if err = os.WriteFile(b.pinned.Module, old, 0600); err != nil {
		t.Fatal(err)
	}
	b.close()
	reject()
}
