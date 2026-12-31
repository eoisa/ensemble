package main

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/eoisa/isa-harness/internal/capacity"
	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/intake"
	"github.com/eoisa/isa-harness/internal/project"
	"github.com/eoisa/isa-harness/internal/sandbox"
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
	return archivedDeliveryFile(t, "check-delivery", name, digest[name])
}

func jointArchive(t *testing.T, name string) []byte {
	t.Helper()
	digest := map[string]string{
		"additional.ndjson":     "e7b81035857965eebb42195dc1ebd4fdde4d897de31779bd7f2c6825dbe9a925",
		"accepted.json":         "e4a0f989eae8fed6c7787e542f83b2347a670c8fcbcb3e1531d2921e81712ab1",
		"accepted-trace.ndjson": "536e9cacdb5a6deb0bc724bcc7e2b21c5b605eac708cf1445a0d1553d4eec3af",
		"accepted.ndjson":       "ab9199c6745d905c214e3fa07a892508de0378fcef723e589968397397ebe2ca",
		"rejected.json":         "385d42d3bd3dcd1a25381bf919254c4b4d4e79abd5d01ea2c923f3d45d34d214",
		"rejected-trace.ndjson": "167d4ec8a0a5df3599e4ca969fecf262aabb3108e695b90006ec9c96b6627f4a",
		"rejected.ndjson":       "b8a875f7c6d527f209168130bd70da39b1e7902acc008d3de562f44855c05dc6",
	}
	return archivedDeliveryFile(t, "check-invitation", name, digest[name])
}

func archivedDeliveryFile(t *testing.T, folder, name, pin string) []byte {
	t.Helper()
	if pin == "" {
		t.Fatal("missing digest", name)
	}
	raw, err := os.ReadFile(filepath.Join("../../docs/results", folder, name))
	if err != nil || core.Digest(raw) != pin {
		t.Fatalf("missing or different evidence %s: %v", name, err)
	}
	return raw
}

func TestDeliveryArchive(t *testing.T) {
	t.Run("setup", func(t *testing.T) { checkDeliveryArchive(t, deliveryArchive, false) })
	t.Run("invitation", func(t *testing.T) { checkDeliveryArchive(t, jointArchive, true) })
}

func checkDeliveryArchive(t *testing.T, archive func(*testing.T, string) []byte, joint bool) {
	expected, baseline, private, jobs, perJob, correction := 54, 46, 12, 48, 6, 5
	wrong, right := "ready", "invalid"
	holdoutFile := "examples/holdouts/setup.json"
	if joint {
		expected, baseline, private, jobs, perJob, correction = 48, 23, 18, 36, 8, 0
		wrong, right = "workspace", "denied"
		holdoutFile = "examples/holdouts/return.json"
	}
	var completed reviewReceipt
	var refused struct {
		Action  string          `json:"action"`
		Mission string          `json:"mission"`
		Fleet   *deliveryResult `json:"fleet"`
	}
	if json.Unmarshal(archive(t, "accepted.json"), &completed) != nil ||
		json.Unmarshal(archive(t, "rejected.json"), &refused) != nil ||
		!completed.Verified || completed.Mission != refused.Mission || refused.Action != "withheld" ||
		completed.Checks != expected || completed.Holdout == nil || completed.Holdout.Total != private || completed.Holdout.Passed == nil || !*completed.Holdout.Passed ||
		completed.Fleet == nil || refused.Fleet == nil || completed.Fleet.Mission == refused.Fleet.Mission {
		t.Fatal("wrong review receipts")
	}

	read := func(name string) []byte {
		b, err := os.ReadFile("../../" + name)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	var base project.Submission
	var edits []project.Edit
	if !joint {
		var plan intake.Plan
		if json.Unmarshal(read("examples/intake/setup-plan.json"), &plan) != nil || completed.Selection != nil {
			t.Fatal("plan")
		}
		path := "examples/intake/setup.js"
		base = project.Submission{Snapshot: project.Snapshot{Base: completed.Parent, Name: plan.Name, Brief: plan.Brief, Files: map[string]string{path: string(read(path))}}, Checks: plan.Checks, Measurements: plan.Measurements}
		edits = []project.Edit{{Path: path, Before: "completed <= required", After: "completed < required"}}
	} else {
		var portfolio intake.Portfolio
		raw := read("examples/intake/portfolio.json")
		choice := completed.Selection
		if json.Unmarshal(raw, &portfolio) != nil || choice == nil || choice.Input != core.Digest(raw) || choice.Selected != "Invitation return" || choice.Checker != completed.Checker || len(portfolio.Areas) != 3 {
			t.Fatal("portfolio")
		}
		area := portfolio.Areas[2]
		handler, helper := "examples/intake/destination.js", "examples/intake/invitation.js"
		base = project.Submission{Snapshot: project.Snapshot{Base: completed.Parent, Name: portfolio.Name, Brief: area.Brief + "\n\n" + choice.Rationale, Files: map[string]string{handler: string(read(handler)), helper: string(read(helper))}}, Checks: &area.Checks}
		edits = []project.Edit{{Path: handler, Before: "!member && !consent", After: "!member || !consent"}, {Path: helper, Before: "ageMinutes <= 30", After: "ageMinutes < 30"}}
	}
	baselines, err := base.Prepare()
	if err != nil {
		t.Fatal(err)
	}
	protected, err := base.Checks.Inspect(base.Snapshot)
	source, _ := json.Marshal(base)
	if err != nil || completed.BaseHash != base.Hash() || completed.SourceSHA256 != core.Digest(append(source, '\n')) || protected.Digest != completed.Suite ||
		project.ReviewHash(base.Snapshot, protected, baselines) != completed.ReviewHash || core.Digest(read(holdoutFile)) != completed.Holdout.SHA256 {
		t.Fatal("wrong starting point")
	}
	next, diff, err := base.Apply(edits)
	if err != nil || next.Hash() != completed.CandidateHash || core.Digest([]byte(diff)) != completed.PatchSHA256 {
		t.Fatal("wrong change", err)
	}
	patch := core.PatchExport{Mission: completed.Mission, Revision: completed.Revision, Candidate: completed.Candidate, Verdict: completed.Verdict, Snapshot: completed.Snapshot,
		BaseHash: base.Hash(), CandidateHash: next.Hash(), ReviewHash: completed.ReviewHash, Digest: completed.PatchSHA256, Diff: diff}

	if joint && !completed.Selection.MatchesBaseline(baseline, protected) {
		t.Fatal("wrong portfolio selection")
	}
	owner, err := prepareHoldout(read(holdoutFile), base)
	if err != nil || owner.report.Total != private || len(owner.checks) != len(completed.Holdout.Groups) {
		t.Fatal("invalid owner checks", err)
	}
	var held []project.FunctionCase
	for _, group := range owner.checks {
		held = append(held, group.Cases...)
	}
	approved, err := workset.Parse(bytes.NewReader(archive(t, "additional.ndjson")))
	if err != nil || approved.CheckTemplate(base.Snapshot, base.Checks, held) != nil {
		t.Fatal("overlapping or unauthorized template", err)
	}
	var checker config.Evaluator
	if module := os.Getenv("ISA_TEST_INVITE_MODULE"); module != "" {
		guest, err := boundedFile(module, 32<<20)
		if err != nil {
			t.Fatal(err)
		}
		checker = config.Evaluator{Module: module, Digest: core.Digest(guest)}
		evaluator, err := sandbox.OpenBaseline(t.Context(), checker)
		if err != nil {
			t.Fatal(err)
		}
		defer evaluator.Close()
		confirm := func(s project.Snapshot, checks *project.FunctionChecks, expected int) {
			t.Helper()
			actual, err := evaluator.Baseline(t.Context(), s, checks)
			if err != nil || actual != expected {
				t.Fatalf("expected %d, got %d: %v", expected, actual, err)
			}
		}
		confirm(base.Snapshot, base.Checks, baseline)
		confirm(next, base.Checks, expected)
		for i, group := range owner.checks {
			result := completed.Holdout.Groups[i]
			if result.Candidate == nil || *result.Candidate != len(group.Cases) || result.Total != *result.Candidate || result.Name != owner.report.Groups[i].Name {
				t.Fatal("wrong owner case group")
			}
			confirm(base.Snapshot, &group, result.Baseline)
			confirm(next, &group, *result.Candidate)
		}
		t.Logf("Original %d/%d → %d/%d · %d held-out checks repeated before and after the patch", baseline, expected, expected, expected, private)
	}

	var first *workset.Prepared
	for i, label := range []string{"rejected", "accepted"} {
		result := []*deliveryResult{refused.Fleet, completed.Fleet}[i]
		set, err := workset.Parse(bytes.NewReader(archive(t, label+".ndjson")))
		if err != nil {
			t.Fatal(err)
		}
		if first == nil {
			first = set
		} else {
			if set.Manifest().Program != first.Manifest().Program || set.Manifest().Digest == first.Manifest().Digest {
				t.Fatal("expected same program with different examples")
			}
			for n := 1; n <= jobs; n++ {
				a, _ := first.Checks(n)
				b, _ := set.Checks(n)
				if n == jobs {
					if a.Cases[correction].Expect.Value != wrong || b.Cases[correction].Expect.Value != right {
						t.Fatal("wrong correction")
					}
					a.Cases[correction].Expect = b.Cases[correction].Expect
				}
				one, _ := json.Marshal(a)
				two, _ := json.Marshal(b)
				if !bytes.Equal(one, two) {
					t.Fatal("additional examples differ elsewhere", n)
				}
			}
		}
		template, err := set.Substitute(base.Snapshot)
		if err != nil || template.CheckTemplate(base.Snapshot, base.Checks, held) != nil || !maps.Equal(set.Source().Files, next.Files) || i == 1 && template.Manifest() != approved.Manifest() ||
			patch.Delivery(template.Manifest().Digest) != result.Delivery || result.Profile.Manifest != set.Manifest() ||
			result.Profile.Checker != completed.Checker || result.Replayed != jobs || result.Passed != (i == 1) {
			t.Fatal("wrong parent or template", err)
		}
		trace := archive(t, label+"-trace.ndjson")
		summary, grades, err := capacity.Grades(bytes.NewReader(trace), set, "")
		if err != nil || summary.Window.Corpus != result.Profile || summary.Window.Mission != result.Mission ||
			summary.Window.Final != result.Grades || result.Grades != (workset.Tally{Jobs: jobs, Passing: jobs - 1 + i, Cases: 288, Passed: 287 + i}) ||
			len(grades) != jobs || grades[jobs] != perJob-1+i {
			t.Fatal("inconsistent receipt", label, err)
		}
		if _, _, err := capacity.Grades(bytes.NewReader(trace), template, ""); err == nil {
			t.Fatal("trace accepted the original code")
		}
		if checker.Module != "" {
			// Re-execute our synthetic programs using the reviewed checkout's
			// own guest. Never attribute that guest's identity to the old run.
			if err := replayJobs(t.Context(), checker, set, grades, 2, false); err != nil {
				t.Fatal(err)
			}
			t.Logf("%s · %d/%d matched · %d jobs re-executed · same checker bytes %t", label, result.Grades.Passed, result.Grades.Cases, jobs, checker.Digest == completed.Checker)
		}
	}
}
