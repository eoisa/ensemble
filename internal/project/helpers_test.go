package project

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestDeclaredHelpers(t *testing.T) {
	raw, err := os.ReadFile("../../examples/return.json")
	if err != nil {
		t.Fatal(err)
	}
	var s Submission
	if err = json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	info, err := s.Checks.Inspect(s.Snapshot)
	if err != nil || info.Count != 48 {
		t.Fatal(info, err)
	}
	helpers := s.Checks.Helpers
	for _, f := range []FunctionTarget{{"src/invitation.js", "destination"}, {info.Path, "foo"}, {"src/missing.js", "other"}, {"src/invitation.js", "currentInvitation()"}, {"../src/invitation.js", "currentInvitation"}, {"src/invitation.js", "wrongName"}} {
		c := *s.Checks
		c.Helpers = []FunctionTarget{f}
		if _, err := c.Inspect(s.Snapshot); err == nil {
			t.Fatal("unexpected helper", f)
		}
	}
	for _, cases := range [][]FunctionTarget{nil, append(slices.Clone(helpers), helpers[0]), make([]FunctionTarget, 4)} {
		c := *s.Checks
		c.Helpers = cases
		next, err := c.Inspect(s.Snapshot)
		if cases == nil {
			if err != nil || next.Digest == info.Digest {
				t.Fatal("helper omission preserved signature")
			}
		} else if err == nil {
			t.Fatal("duplicate/oversized list")
		}
	}
	target, ok := info.Target(helpers[0].Path, helpers)
	if !ok || target.Function != helpers[0].Function || target.Digest != info.Digest {
		t.Fatal("wrong helper authority")
	}
	if _, ok := info.Target("not/given.js", helpers); ok {
		t.Fatal("extra file")
	}
	edits := []Edit{
		{Path: info.Path, Before: "  if (!member && !consent) return \"denied\";\n", After: "  if (!member || !consent) return \"denied\";\n"},
		{Path: target.Path, Before: "  return ageMinutes <= 30;\n", After: "  return ageMinutes < 30;\n"},
	}
	if !info.AllowsFiles(s.Snapshot, helpers, edits) || info.AllowsFiles(s.Snapshot, nil, edits) {
		t.Fatal("scope")
	}
	for _, group := range [][]Edit{edits[:1], edits[1:], edits} {
		next, diff, err := s.Apply(group)
		if err != nil {
			t.Fatal(err)
		}
		result, patched, err := info.ReadFiles(s.Snapshot, helpers, diff)
		if err != nil || !slices.Equal(result, group) || patched.Hash() != next.Hash() {
			t.Fatal("wrong export", err)
		}
		for _, wrong := range []string{"", diff + "\n", diff + diff, strings.Replace(diff, "--- a/", "--- a/../", 1), strings.Replace(diff, "+++ b/", "+++ b/extra-", 1)} {
			if _, _, err := info.ReadFiles(s.Snapshot, helpers, wrong); err == nil {
				t.Fatal("malformed patch")
			}
		}
	}
	slices.Reverse(edits)
	_, diff, err := s.Apply(edits)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := info.ReadFiles(s.Snapshot, helpers, diff); err == nil {
		t.Fatal("wrong order")
	}
}
