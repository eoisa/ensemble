package project

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestPairBinding(t *testing.T) {
	raw, err := os.ReadFile("../../examples/setup.json")
	if err != nil {
		t.Fatal(err)
	}
	var s Submission
	if err = json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	single, err := s.Checks.Inspect(s.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	s.Checks.PairStatements = true
	pair, err := s.Checks.Inspect(s.Snapshot)
	if err != nil || !pair.PairStatements || pair.Digest == single.Digest || ReviewHash(s.Snapshot, pair, nil) == ReviewHash(s.Snapshot, single, nil) {
		t.Fatal(pair, err)
	}
	s.Checks.Helpers = []FunctionTarget{{Path: s.Checks.Path, Function: "shadow"}}
	if _, err = s.Checks.Inspect(s.Snapshot); err == nil {
		t.Fatal("pair and helpers")
	}
}

func TestPair(t *testing.T) {
	const file = "src/gate.js"
	info := CheckInfo{Path: file, PairStatements: true}
	single := info
	single.PairStatements = false
	for _, eol := range []string{"\n", "\r\n"} {
		for _, gap := range []int{0, 2, 14} {
			a := Edit{file, "  if (!member && !optIn) return false;" + eol, "  if (!member || !optIn) return false;" + eol}
			b := Edit{file, "  return age <= 30;" + eol, "  return age < 30;" + eol}
			prefix := "function gate(member,optIn,age) {" + eol
			middle := strings.Repeat("  // keep this line"+eol, gap)
			original := prefix + a.Before + middle + b.Before + "}"
			expected := prefix + a.After + middle + b.After + "}"
			s := Snapshot{Name: "Product", Base: "first", Files: map[string]string{file: original}}
			edit, ok := info.Pair(s, b, a)
			if !ok || edit.After != expected || edit.Before != original {
				t.Fatal(eol, gap, edit)
			}
			if other, ok := info.Pair(s, a, b); !ok || other != edit {
				t.Fatal("order")
			}
			if _, ok := single.Pair(s, a, b); ok || single.AllowsFiles(s, nil, []Edit{edit}) || info.Allows(s, []Edit{edit}) || !info.AllowsFiles(s, nil, []Edit{edit}) {
				t.Fatal("worker or checker boundary")
			}
			next, diff, err := s.Apply([]Edit{edit})
			if err != nil || next.Files[file] != expected {
				t.Fatal(err)
			}
			read, repeated, err := info.ReadFiles(s, nil, diff)
			if err != nil || len(read) != 1 || read[0] != edit || repeated.Hash() != next.Hash() {
				t.Fatal("replay", diff, err)
			}
			if _, _, err = single.ReadFiles(s, nil, diff); err == nil {
				t.Fatal("pair without permission")
			}
			for _, bad := range []string{diff + diff, strings.Replace(diff, "@@ -", "@@ -1", 1), strings.Replace(diff, "  return age <= 30;", "  return age <= 29;", 1), strings.Replace(diff, "b/"+file, "b/edit.js", 1), strings.Replace(diff, b.After, "", 1), diff + "+  return true;\n"} {
				if _, _, err = info.ReadFiles(s, nil, bad); err == nil {
					t.Fatal("accepted forged patch", bad)
				}
			}
			for _, part := range []Edit{a, {file, b.Before, ""}, {file, b.Before, a.After}, {file, b.Before, a.Before}, {file, b.Before, "  return x; return y;" + eol}, {file, b.Before, "return age < 30;" + eol}, {file, b.Before, "  return age < 30;"}, {"elsewhere.js", b.Before, b.After}} {
				if _, ok = info.Pair(s, a, part); ok {
					t.Fatal("accepted component", part)
				}
			}
			for _, bad := range []string{strings.Replace(expected, "gate(", "leak(", 1), expected + "\n", strings.Replace(expected, b.After, b.Before, 1), strings.Replace(expected, a.After, "//oops"+eol, 1), strings.Replace(expected, a.After, b.After, 1)} {
				if info.AllowsFiles(s, nil, []Edit{{file, original, bad}}) {
					t.Fatal("unchecked content", bad)
				}
			}
			extra := Edit{file, original, strings.Replace(original, "}", a.Before+"}", 1)}
			dupe, _, err := s.Apply([]Edit{extra})
			if err != nil {
				t.Fatal(err)
			}
			if _, ok = info.Pair(dupe, a, b); ok {
				t.Fatal("ambiguous anchor")
			}
		}
	}
}
