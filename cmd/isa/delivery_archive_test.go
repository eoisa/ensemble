package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/eoisa/isa-harness/internal/capacity"
	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/intake"
	"github.com/eoisa/isa-harness/internal/project"
	"github.com/eoisa/isa-harness/internal/workset"
)

func deliveryArchive(t *testing.T, name string) []byte {
	t.Helper()
	digest := map[string]string{
		"additional.ndjson":     "5e89fe2845e5bf6df84320b11fbf2c63a4de4527c57fc89f1d4c709d533a9e69",
		"accepted-trace.ndjson": "98d806c314489d492982ebd09742c612980d81f63ab030d0de5de6ff22930b44",
		"accepted.ndjson":       "66b6fd194404463fd4739ca624bcb6a5582b8eb362607ce9241079cc5ae13efc",
		"rejected-trace.ndjson": "5364a1288603fe420d205ff93e932a4bd12d24537f4476cfba8c16dc1be0182c",
		"rejected.ndjson":       "c02d74f2eb94fbe1b5a4424a8e9ba262ac46418567700bf36dd5d22a51c56e4b",
		"accepted.json":         "8e502a168ab19070e974fe4605aa47800400876c5558fd14ca28ec427a43dfa2",
		"rejected.json":         "bfeacd89b6a84d5aea8b5a5005c6f219487578af5705d4d99d6215698d8df199",
	}
	raw, err := os.ReadFile(filepath.Join("../../docs/results/check-delivery", name))
	if err != nil || core.Digest(raw) != digest[name] {
		t.Fatalf("missing or different evidence %s: %v", name, err)
	}
	return raw
}

func TestDeliveryArchive(t *testing.T) {
	var completed reviewReceipt
	var refused struct {
		Action  string          `json:"action"`
		Mission string          `json:"mission"`
		Fleet   *deliveryResult `json:"fleet"`
	}
	if json.Unmarshal(deliveryArchive(t, "accepted.json"), &completed) != nil ||
		json.Unmarshal(deliveryArchive(t, "rejected.json"), &refused) != nil ||
		!completed.Verified || completed.Mission != refused.Mission || refused.Action != "withheld" ||
		completed.Checks != 54 || completed.Holdout == nil || completed.Holdout.Total != 12 || completed.Holdout.Passed == nil || !*completed.Holdout.Passed ||
		completed.Fleet == nil || refused.Fleet == nil || completed.Fleet.Mission == refused.Fleet.Mission {
		t.Fatal("wrong review receipts")
	}

	const path = "examples/intake/setup.js"
	read := func(name string) []byte {
		b, err := os.ReadFile("../../" + name)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	var plan intake.Plan
	if json.Unmarshal(read("examples/intake/setup-plan.json"), &plan) != nil {
		t.Fatal("plan")
	}
	base := project.Submission{Snapshot: project.Snapshot{Base: completed.Parent, Name: plan.Name, Brief: plan.Brief, Files: map[string]string{path: string(read(path))}}, Checks: plan.Checks, Measurements: plan.Measurements}
	baselines, err := base.Prepare()
	if err != nil {
		t.Fatal(err)
	}
	protected, err := base.Checks.Inspect(base.Snapshot)
	source, _ := json.Marshal(base)
	if err != nil || completed.BaseHash != base.Hash() || completed.SourceSHA256 != core.Digest(append(source, '\n')) || protected.Digest != completed.Suite ||
		project.ReviewHash(base.Snapshot, protected, baselines) != completed.ReviewHash || core.Digest(read("examples/holdouts/setup.json")) != completed.Holdout.SHA256 {
		t.Fatal("wrong starting point")
	}
	next, diff, err := base.Apply([]project.Edit{{Path: path, Before: "completed <= required", After: "completed < required"}})
	if err != nil || next.Hash() != completed.CandidateHash || core.Digest([]byte(diff)) != completed.PatchSHA256 {
		t.Fatal("wrong change", err)
	}
	patch := core.PatchExport{Mission: completed.Mission, Revision: completed.Revision, Candidate: completed.Candidate, Verdict: completed.Verdict, Snapshot: completed.Snapshot,
		BaseHash: base.Hash(), CandidateHash: next.Hash(), ReviewHash: completed.ReviewHash, Digest: completed.PatchSHA256, Diff: diff}

	var first *workset.Prepared
	for i, label := range []string{"rejected", "accepted"} {
		result := []*deliveryResult{refused.Fleet, completed.Fleet}[i]
		set, err := workset.Parse(bytes.NewReader(deliveryArchive(t, label+".ndjson")))
		if err != nil {
			t.Fatal(err)
		}
		if first == nil {
			first = set
		} else {
			if set.Manifest().Program != first.Manifest().Program || set.Manifest().Digest == first.Manifest().Digest {
				t.Fatal("expected same file with different examples")
			}
			for n := 1; n <= 48; n++ {
				a, _ := first.Checks(n)
				b, _ := set.Checks(n)
				if n == 48 {
					if a.Cases[5].Expect.Value != "ready" || b.Cases[5].Expect.Value != "invalid" {
						t.Fatal("wrong correction")
					}
					a.Cases[5].Expect = b.Cases[5].Expect
				}
				one, _ := json.Marshal(a)
				two, _ := json.Marshal(b)
				if !bytes.Equal(one, two) {
					t.Fatal("additional examples differ elsewhere", n)
				}
			}
		}
		template, err := set.Substitute(base.Snapshot)
		if err != nil || template.CheckTemplate(base.Snapshot, base.Checks, nil) != nil || set.Source().Files[path] != next.Files[path] ||
			patch.Delivery(template.Manifest().Digest) != result.Delivery || result.Profile.Manifest != set.Manifest() ||
			result.Profile.Checker != completed.Checker || result.Replayed != 48 || result.Passed != (i == 1) {
			t.Fatal("wrong parent or template", err)
		}
		trace := deliveryArchive(t, label+"-trace.ndjson")
		summary, grades, err := capacity.Grades(bytes.NewReader(trace), set, "")
		if err != nil || summary.Window.Corpus != result.Profile || summary.Window.Mission != result.Mission ||
			summary.Window.Final != result.Grades || result.Grades != (workset.Tally{Jobs: 48, Passing: 47 + i, Cases: 288, Passed: 287 + i}) ||
			len(grades) != 48 || grades[48] != 5+i {
			t.Fatal("inconsistent receipt", label, err)
		}
		if _, _, err := capacity.Grades(bytes.NewReader(trace), template, ""); err == nil {
			t.Fatal("trace accepted the original code")
		}
		if module := os.Getenv("ISA_TEST_INVITE_MODULE"); module != "" {
			guest, err := boundedFile(module, 32<<20)
			if err != nil {
				t.Fatal(err)
			}
			checker := config.Evaluator{Module: module, Digest: core.Digest(guest)}
			// Re-execute our synthetic programs using the reviewed checkout's
			// own guest. Never attribute that guest's identity to the old run.
			if err := replayJobs(t.Context(), checker, set, grades, 2, false); err != nil {
				t.Fatal(err)
			}
			t.Logf("%s · %d/%d matched · 48 jobs re-executed · same checker bytes %t", label, result.Grades.Passed, result.Grades.Cases, checker.Digest == completed.Checker)
		}
	}
}
