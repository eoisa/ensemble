package main

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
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

func finishArchive(t *testing.T, name string) []byte {
	t.Helper()
	digest := map[string]string{
		"accepted.json":         "6c848d152d2be73729ffeabffc35862722371068b9d7ca0c352b9d12bfa04815",
		"rejected.json":         "e4a711897c8ece976345c9e61de6137fb80cd5ebb0486d3bddffd5c99e7d1964",
		"accepted-trace.ndjson": "e41a34a1b3cec5e9144302bc0582052ba2a845fcc731adfa07511f1914e26ff7",
		"accepted.ndjson":       "1d4ea0d3591cad945f3c7872c6dc1016e44ad5af544b4d723d27953f132a7b94",
		"additional.ndjson":     "ec41819e90713f4942efd5409da00d12fa21978ac52b052ad983f1fb082280a7",
		"rejected-trace.ndjson": "f1ddfe8eae6763bca49f14c4c1a29631afb35ffa51c3d4d4e578c0ff5282ebf0",
		"rejected.ndjson":       "e0035845ea7e576a54054d7c1c229d21540ec62403fb4d33697b6be447368a49",
	}
	return archivedDeliveryFile(t, "check-finish", name, digest[name])
}

func eventArchive(t *testing.T, name string) []byte {
	t.Helper()
	digest := map[string]string{
		"accepted-trace.ndjson": "3278d8085eda46cdc87b4efdadeb04d2a9c85a33f06c608c3e50dc811a54d310",
		"accepted.json":         "febb1c52aa30b1cd1cd818e5e58ec0498ada5b83b3879f768af4d04e5212479e",
		"accepted.ndjson":       "b5b8cbfced92204fa10225dd3f514c87b475ddfec21006f4a7c424ec16186a2f",
		"additional.ndjson":     "38bcffae043fe89d084126a8a942b1496eb20fc5dabee8b630893e1ed98d09f8",
		"events.json":           "b508718db33ce1a317281093929fce9bc700e7d59694eceb1df0c62370d67297",
		"rejected-trace.ndjson": "085a5a95f1d19ded98ce471f313e347f28b380583e7872da2ea81fae2d46d374",
		"rejected.json":         "9fda500fc38b26d96433c30ea8807e2d74b76958a02dc5b7a06f87382b882086",
		"rejected.ndjson":       "e0f9d6339e5a11250be934d23acfeb1c6381005d060c6f3cb90d27e108431857",
	}
	return archivedDeliveryFile(t, "check-event", name, digest[name])
}

func moduleArchive(t *testing.T, name string) []byte {
	t.Helper()
	digest := map[string]string{
		"accepted-trace.ndjson": "5564c744e8d85e2edae93ad34cad2d01107ef33efc3ee8922bc78363ba0dc3b5",
		"accepted.json":         "cc59800a20210fb86e8e57789664d052a35998dac72c8f11af70064d140d94d9",
		"accepted.ndjson":       "50a3807e1998806b67aff84b642738a91d3fbf6c2ea8940b1dff9ed09c3ebb26",
		"additional.ndjson":     "723251fa1337c2ede5b9ebc0207b203e5461837b4b8492b216fd287b31339750",
		"rejected-trace.ndjson": "235561924c221b31d506b5b3575dd2bf9b56d1ed8c35ec8a72df1d9188c63bf2",
		"rejected.json":         "7bfacad0636648c4912a36d3539ff8398728f75a799179e77763c48fa17a10ef",
		"rejected.ndjson":       "17937d815b945c85356734f8f58f36228fda5c34df1ca1a605059b82bf0d76b1",
	}
	return archivedDeliveryFile(t, "check-module", name, digest[name])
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
	t.Run("event", func(t *testing.T) { checkDeliveryArchive(t, eventArchive, "event") })
	t.Run("module", func(t *testing.T) { checkDeliveryArchive(t, moduleArchive, "module") })
	t.Run("finish", func(t *testing.T) { checkDeliveryArchive(t, finishArchive, "finish") })
	t.Run("setup", func(t *testing.T) { checkDeliveryArchive(t, deliveryArchive, "setup") })
	t.Run("invitation", func(t *testing.T) { checkDeliveryArchive(t, jointArchive, "invitation") })
}

func checkDeliveryArchive(t *testing.T, archive func(*testing.T, string) []byte, sample string) {
	joint, matrix := sample == "invitation", sample == "finish" || sample == "module" || sample == "event"
	expected, baseline, private, jobs, perJob, correction := 54, 46, 12, 48, 6, 5
	wrong, right := "ready", "invalid"
	holdoutFile := "examples/holdouts/setup.json"
	if joint {
		expected, baseline, private, jobs, perJob, correction = 48, 23, 18, 36, 8, 0
		wrong, right = "workspace", "denied"
		holdoutFile = "examples/holdouts/return.json"
	}
	if matrix {
		expected, baseline, private, jobs, perJob = 36, 30, 12, 64, 512
		holdoutFile = "examples/holdouts/finish.json"
	}
	correctedJob := jobs
	if matrix {
		correctedJob = 1
	}
	total := jobs * perJob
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
	if matrix {
		var portfolio intake.Portfolio
		raw := read("examples/intake/finish-portfolio.json")
		if sample == "event" {
			raw = archive(t, "events.json")
		}
		choice := completed.Selection
		if json.Unmarshal(raw, &portfolio) != nil || choice == nil || choice.Input != core.Digest(raw) || choice.Selected != "Getting started" || choice.Checker != completed.Checker || len(portfolio.Areas) != 2 {
			t.Fatal("checklist portfolio")
		}
		area := portfolio.Areas[1]
		path := "examples/intake/finish.js"
		base = project.Submission{Snapshot: project.Snapshot{Base: completed.Parent, Name: portfolio.Name, Brief: area.Brief + "\n\n" + choice.Rationale, Files: map[string]string{path: string(read(path))}}, Checks: &area.Checks}
		if sample == "module" {
			base.Files[path] = "export " + base.Files[path]
			if completed.VerdictUnix <= 0 {
				t.Fatal("missing export timestamp")
			}
		}
		edits = []project.Edit{{Path: path, Before: "completed > required", After: "completed >= required"}}
		if sample == "event" {
			var original project.Submission
			if err := json.Unmarshal(read("examples/signup.json"), &original); err != nil || original.Checks == nil || original.Brief != area.Brief || completed.VerdictUnix <= 0 {
				t.Fatal("missing signup fixture or delivery timestamp", err)
			}
			wanted, _ := json.Marshal(original.Checks)
			actual, _ := json.Marshal(base.Checks)
			if !bytes.Equal(wanted, actual) || !slices.Equal(base.Checks.ObjectFields, []string{"verified", "completed", "required"}) {
				t.Fatal("changed signup examples or field order")
			}
			base.Files[path] = original.Files[path]
			edits = []project.Edit{{Path: path, Before: "event.completed > event.required", After: "event.completed >= event.required"}}
		}
	} else if !joint {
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

	if (joint || matrix) && !completed.Selection.MatchesBaseline(baseline, protected) {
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
		if matrix {
			verifyChecklistTable(t, set, i == 0, base.Checks.ObjectFields)
		}
		if first == nil {
			first = set
		} else {
			if set.Manifest().Program != first.Manifest().Program || set.Manifest().Digest == first.Manifest().Digest {
				t.Fatal("expected same program with different examples")
			}
			for n := 1; !matrix && n <= jobs; n++ {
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
			summary.Window.Final != result.Grades || result.Grades != (workset.Tally{Jobs: jobs, Passing: jobs - 1 + i, Cases: total, Passed: total - 1 + i}) ||
			len(grades) != jobs || grades[correctedJob] != perJob-1+i {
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

// Check every expected Boolean independently of the table's rule.
// Permitting exactly one injected disagreement in the first run also
// fixes its job number for comparison to the service receipts.
func verifyChecklistTable(t *testing.T, set *workset.Prepared, rejected bool, fields project.ObjectFields) {
	t.Helper()
	m := set.Manifest()
	if m.ObjectInput != (fields != nil) || m.Jobs != 64 || m.Cases != 32768 || m.JobSeconds != 45 || m.Retries != 1 || set.Matrix() == nil || m.Engine != "" {
		t.Fatal("wrong matrix bounds")
	}
	table, err := set.Matrix().Compile(m)
	if err != nil {
		t.Fatal(err)
	}
	var seen [2][128][128]bool
	count := 0
	for n := 1; n <= m.Jobs; n++ {
		entry, ok := set.Entry(n)
		if !ok || entry.Count != 512 {
			t.Fatal("missing or uneven job", n)
		}
		err := table.Walk(entry, func(page *project.FunctionChecks) error {
			if !slices.Equal(fields, page.ObjectFields) {
				t.Fatal("wrong field order in delivery table")
			}
			for _, c := range page.Cases {
				if len(c.Args) != 3 {
					t.Fatal("unexpected argument count")
				}
				verified, a := c.Args[0].Value.(bool)
				done, b := c.Args[1].Value.(int64)
				need, d := c.Args[2].Value.(int64)
				if !a || !b || !d || done < 0 || done >= 128 || need < 32 || need >= 160 {
					t.Fatal("outside reviewed range")
				}
				row := 0
				if verified {
					row = 1
				}
				if seen[row][done][need-32] {
					t.Fatal("repeated tuple")
				}
				seen[row][done][need-32] = true
				want := verified && done >= need
				if rejected && !verified && done == 0 && need == 32 {
					if n != 1 {
						t.Fatal("incorrect job for the injected disagreement")
					}
					want = true
				}
				if c.Expect.Value != want {
					t.Fatal("unexpected decision", n, verified, done, need)
				}
				count++
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if count != m.Cases {
		t.Fatal("incomplete coverage")
	}
}
