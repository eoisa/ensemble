package sandbox

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
)

// The first change fixes a real role error or merely passes another
// unused argument. The invitation helper always needs a boundary repair.
func TestIsolatedOmissionChecker(t *testing.T) {
	module := os.Getenv("ISA_TEST_INVITE_MODULE")
	if module == "" || testing.Short() {
		t.Skip("use make checker")
	}
	read := func(name string) []byte {
		t.Helper()
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	root := t.TempDir()
	write := func(name string, b []byte) string {
		t.Helper()
		f := filepath.Join(root, name)
		if err := os.WriteFile(f, b, 0600); err != nil {
			t.Fatal(err)
		}
		return f
	}
	owner := bytes.ReplaceAll(read("../../examples/holdouts/return.json"), []byte("examples/intake/"), []byte("src/"))
	pin := config.HoldoutPin{File: write("extra", owner), SHA256: core.Digest(owner)}
	digest := core.Digest(read(module))
	e, err := OpenEvaluator(t.Context(), config.Evaluator{Module: module, Digest: digest})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	build := func(t *testing.T, neutral, privateOnly bool) (config.Sandbox, core.Dispatch) {
		t.Helper()
		var src project.Submission
		if err := json.Unmarshal(read("../../examples/return.json"), &src); err != nil {
			t.Fatal(err)
		}
		src.Base = strings.Repeat("3", 40)
		role := project.Edit{Path: "src/destination.js", Before: "  if (!member && !consent) return \"denied\";\n", After: "  if (!member || !consent) return \"denied\";\n"}
		if neutral {
			src.Files[role.Path] = strings.Replace(src.Files[role.Path], role.Before, role.After, 1)
			role.Before = "  if (currentInvitation(ageMinutes, invited)) return \"workspace\";\n"
			role.After = "  if (currentInvitation(ageMinutes, invited, member)) return \"workspace\";\n"
		}
		if privateOnly {
			// Only the owner's extra groups exercise a missing permission.
			src.Checks.Cases = slices.DeleteFunc(src.Checks.Cases, func(x project.FunctionCase) bool { return x.Args[2].Value != x.Args[3].Value })
		}
		helper := project.Edit{Path: "src/invitation.js", Before: "  return ageMinutes <= 30;\n", After: "  return ageMinutes < 30;\n"}
		raw, err := json.Marshal(src)
		if err != nil {
			t.Fatal(err)
		}
		_, detached, contract, err := Detach(t.Context(), e, raw, false)
		if err != nil {
			t.Fatal(err)
		}
		src.ID = "src_omission"
		c := config.Sandbox{Module: module, Digest: digest, TestProgress: true, Snapshot: src.ID, Function: &config.FunctionPin{File: write("protected", detached), SHA256: core.Digest(detached), Review: contract.Review, Holdout: &pin}}
		m := core.Mission{ID: "mission_change", Snapshot: src.ID, Mode: core.Connected, SourceReview: contract.Review, Candidate: "patch_a", RequireHoldout: true, Publish: true, Deliverable: "change"}
		a := core.Artifact{ID: m.Candidate, Author: "builder", Base: src.Hash(), Kind: "patch", Edits: []project.Edit{role, helper}}
		next, _, err := src.Apply(a.Edits)
		if err != nil {
			t.Fatal(err)
		}
		n, err := e.Baseline(t.Context(), next, &contract.Tests)
		if err != nil || n != len(contract.Tests.Cases) {
			t.Fatalf("invalid fixture: %d protected examples, %v", n, err)
		}
		a.Hash = next.Hash()
		v := core.Artifact{ID: "proof_a", Kind: "verdict", Verifies: a.ID, Author: "reviewer", Base: a.Base, Hash: a.Hash, Passed: true}
		effect := core.Effect{Mission: m.ID, ID: "effect_a", Target: "1-branch", State: "checking", Attempt: "accept_a", Artifact: a.ID, Verdict: v.ID}
		return c, core.Dispatch{Mission: m, Snapshot: src.Snapshot, Effect: effect, Candidate: a, Verdict: v}
	}
	for _, tc := range []struct {
		name                 string
		neutral, privateOnly bool
	}{
		{"both required", false, false}, {"one needed only by the owner", false, true}, {"unused extra argument", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, d := build(t, tc.neutral, tc.privateOnly)
			check := func(want core.Result) {
				t.Helper()
				if got := CheckRelease(t.Context(), c, d); !reflect.DeepEqual(got, want) {
					t.Fatalf("unexpected result %+v", got)
				}
			}
			pin.RequireEachFile = false
			ordinary := d.HoldoutDecision(true)
			check(ordinary)
			pin.RequireEachFile = true
			unavailable := core.Result{Failed: true, Detail: "Owner checks unavailable"}
			check(unavailable)
			d.Mission.RequireEachFile = true
			if d.HoldoutDecision(true).Holdout.Checked == ordinary.Holdout.Checked {
				t.Fatal("policy missing from receipt")
			}
			check(d.HoldoutDecision(!tc.neutral))
			if !tc.neutral {
				return
			}
			// Omission checking never rewrites the original proposal. A separate
			// verified candidate containing only the useful edit can pass.
			d.Candidate.Edits = d.Candidate.Edits[1:]
			next, _, err := d.Snapshot.Apply(d.Candidate.Edits)
			if err != nil {
				t.Fatal(err)
			}
			check(unavailable)
			d.Candidate.Hash = next.Hash()
			d.Verdict.Hash = next.Hash()
			d.Candidate.ID = "patch_b"
			d.Verdict.Verifies = d.Candidate.ID
			d.Mission.Candidate = d.Candidate.ID
			d.Verdict.ID = "proof_b"
			d.Effect.Artifact = d.Candidate.ID
			d.Effect.Verdict = d.Verdict.ID
			check(d.HoldoutDecision(true))
			expired, cancel := context.WithCancel(t.Context())
			cancel()
			if got := CheckRelease(expired, c, d); !reflect.DeepEqual(got, unavailable) {
				t.Fatal("cancellation accepted", got)
			}
		})
	}
}
