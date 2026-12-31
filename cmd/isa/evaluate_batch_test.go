package main

import (
	"bytes"
	"encoding/json"
	"os"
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
	good, _, err := recheck(t.Context(), first, diff)
	if err != nil || !good.Verified || good.Checker != checker {
		t.Fatal("positive control", err)
	}
	wrong := strings.Replace(diff, "completed < required", "completed > required", 1)
	negative, _, err := recheck(t.Context(), first, wrong)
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
