package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
)

const privateChecks = `{
 "path":"src/setup.js","function":"setupStatus",
 "groups":[
  {"name":"later","cases":[{"args":[41231,41231],"expect":"ready"},{"args":[4,41231],"expect":"continue"},{"args":[-1,41231],"expect":"invalid"}]},
  {"name":"guard","cases":[{"args":[28,18],"expect":"invalid"},{"args":[0,18],"expect":"continue"}]}
 ]
}`

func failChecks() string {
	// One unseen expectation contradicts a candidate that passed the entire original suite.
	return strings.Replace(privateChecks, `"ready"`, `"owner-only-result"`, 1)
}

func saveHoldout(t *testing.T, data string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "checks.json")
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestOwnerHoldoutScope(t *testing.T) {
	raw, err := os.ReadFile("../../examples/setup.json")
	if err != nil {
		t.Fatal(err)
	}
	var sub project.Submission
	if err = json.Unmarshal(raw, &sub); err != nil {
		t.Fatal(err)
	}
	h, err := prepareHoldout([]byte(privateChecks), sub)
	if err != nil || len(h.checks) != 2 || h.report.Total != 5 || h.report.SHA256 != core.Digest([]byte(privateChecks)) {
		t.Fatal(err)
	}
	if h.checks[0].Path != sub.Checks.Path || len(h.checks[0].Cases) != 3 || len(sub.Checks.Cases) != 54 {
		t.Fatal("overwrote the trusted cases")
	}
	for _, edit := range [][2]string{
		{`"groups":`, `"helpers":[],"groups":`},
		{`"path":`, `"path":"src/setup.js","path":`},
		{"src/setup.js", "other.js"}, {"setupStatus", "somethingElse"},
		{`"guard"`, `"later"`}, {`"guard"`, `"a/b"`},
		{"[0,18]", "[-0,1]"}, {"[0,18]", "[28,18]"}, {"[0,18]", "[4,41231]"},
		{"[0,18]", "[4.2,18]"}, {"[0,18]", "[null,18]"},
		{`[28,18],"expect":"invalid"`, `[28,18],"expect":"continue"`},
	} {
		updated := strings.Replace(privateChecks, edit[0], edit[1], 1)
		if updated == privateChecks {
			t.Fatal("missing mutation")
		}
		if _, err := prepareHoldout([]byte(updated), sub); err == nil {
			t.Fatal("accepted invalid holdout", edit[1])
		}
	}
	sub.Checks = nil
	if _, err := prepareHoldout([]byte(privateChecks), sub); err == nil {
		t.Fatal("unapproved function")
	}
}

func exerciseOfflineHoldout(t *testing.T, file, diff string) {
	t.Helper()
	if err := os.WriteFile("held.patch", []byte(diff), 0600); err != nil {
		t.Fatal(err)
	}
	for _, ok := range []bool{false, true} {
		test := privateChecks
		if !ok {
			test = failChecks()
		}
		var out bytes.Buffer
		err := evaluate(t.Context(), []string{"--holdout", saveHoldout(t, test), file, "held.patch"}, &out)
		if (err == nil) != ok {
			t.Fatal("wrong outcome", err)
		}
		var receipt checkReceipt
		if json.Unmarshal(out.Bytes(), &receipt) != nil || strings.Contains(out.String(), `"args"`) || strings.Contains(out.String(), "owner-only-result") {
			t.Fatal("unsafe report")
		}
		h := receipt.Holdout
		if h == nil || h.Passed == nil || *h.Passed != ok || receipt.Verified != ok || h.SHA256 != core.Digest([]byte(test)) || h.Total != 5 || len(h.Groups) != 2 || receipt.Scores == nil || receipt.Scores.Total != 54 {
			t.Fatal("missing grades")
		}
		if h.Groups[0].Baseline != 2 || h.Groups[0].Candidate == nil || (*h.Groups[0].Candidate == 3) != ok || h.Groups[1].Baseline != 2 || h.Groups[1].Candidate == nil || *h.Groups[1].Candidate != 2 {
			t.Fatal("lost the control population")
		}
	}
}
