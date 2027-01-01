package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/project"
)

// Three changes have different evidence. Membership is protected, exact
// expiry appears only in the owner's examples, and coercion changes no test.
func TestTrialOmissions(t *testing.T) {
	root, digest := prepareFunctionChecker(t)
	raw, err := os.ReadFile(filepath.Join(root, "return.json"))
	if err != nil {
		t.Fatal(err)
	}
	var src project.Submission
	if err = json.Unmarshal(raw, &src); err != nil {
		t.Fatal(err)
	}
	const member = "src/member.js"
	src.Checks.Helpers = append(src.Checks.Helpers, project.FunctionTarget{Path: member, Function: "memberAllowed"})
	src.Files[member] = "function memberAllowed(member) {\n  return member;\n}\n"
	src.Files[src.Checks.Path] = strings.Replace(src.Files[src.Checks.Path], "!member &&", "!memberAllowed(member) &&", 1)
	src.Checks.Cases = slices.DeleteFunc(src.Checks.Cases, func(x project.FunctionCase) bool { return x.Args[0].Value == int64(30) })
	changes := []project.Edit{
		{Path: src.Checks.Path, Before: "  if (!memberAllowed(member) && !consent) return \"denied\";\n", After: "  if (!member || !consent) return \"denied\";\n"},
		{Path: "src/invitation.js", Before: "  return ageMinutes <= 30;\n", After: "  return ageMinutes < 30;\n"},
		{Path: member, Before: "  return member;\n", After: "  return !!member;\n"},
	}
	ctx := t.Context()
	_, patch, err := src.Apply(changes)
	if err != nil {
		t.Fatal(err)
	}
	checker, err := openTrialChecker(ctx, 4)
	if err != nil {
		t.Fatal(err)
	}
	defer checker.close()
	r, edits, err := verifyOffline(ctx, src, patch, checker)
	if err != nil || !r.Verified || r.Checker != digest {
		t.Fatal("full proposal", err, r.Summary)
	}
	extra := saveHoldout(t, `{"path":"src/destination.js","function":"destination","groups":[{"name":"later","cases":[{"args":[30,true,true,true],"expect":"home"},{"args":[30,true,true,false],"expect":"denied"}]}]}`)
	owner, err := openHoldout(ctx, extra, src, r.Checker, checker)
	if err != nil {
		t.Fatal(err)
	}
	r.Holdout, err = owner.grade(ctx, src.Snapshot, edits, r)
	if err != nil || r.Holdout.Passed == nil || !*r.Holdout.Passed {
		t.Fatal("full owner grade", err)
	}
	accepted := *r.Holdout.Passed
	approval, _ := json.Marshal(r)
	result, err := checkOmissions(ctx, "invite", src, r, edits, owner)
	failed := false
	want := omissionReview{ID: "invite", Patch: r.Patch, Owner: r.Holdout.SHA256, Files: []fileCheck{
		{Omitted: changes[0].Path, RemovedCall: "memberAllowed"},
		{Omitted: changes[1].Path, Protected: true, Private: &failed},
		{Omitted: member, Protected: true, Private: &accepted, StillPasses: true},
	}}
	if err != nil || !reflect.DeepEqual(result, want) {
		t.Fatalf("file reports %+v, %v", result, err)
	}
	after, _ := json.Marshal(r)
	if string(after) != string(approval) || !reflect.DeepEqual(changes, edits) {
		t.Fatal("modified original evidence")
	}
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if x, err := checkOmissions(stopped, "invite", src, r, edits, owner); err == nil || len(x.Files) != 0 {
		t.Fatal("canceled review returned evidence")
	}
	for _, mutate := range []func(*checkReceipt){
		func(x *checkReceipt) { x.Checker = "stale" },
		func(x *checkReceipt) { x.Candidate = "other" },
		func(x *checkReceipt) { x.Holdout = nil },
		func(x *checkReceipt) { x.Scores = nil },
		func(x *checkReceipt) { x.Verified = false },
	} {
		changed := r
		mutate(&changed)
		if x, err := checkOmissions(ctx, "invite", src, changed, edits, owner); err == nil || len(x.Files) != 0 {
			t.Fatal("accepted changed evidence")
		}
	}
}
