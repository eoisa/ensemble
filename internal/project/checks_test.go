package project

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestProtectedFunctionSuite(t *testing.T) {
	data, err := os.ReadFile("../../examples/setup.json")
	if err != nil {
		t.Fatal(err)
	}
	var sample Submission
	if err := json.Unmarshal(data, &sample); err != nil {
		t.Fatal(err)
	}
	if _, err := sample.Prepare(); err != nil {
		t.Fatal(err)
	}
	inspect := func(s Submission) CheckInfo {
		info, err := s.Checks.Inspect(s.Snapshot)
		if err != nil || info.Path != "src/setup.js" || info.Function != "setupStatus" || info.Count != 54 || len(info.Digest) != 64 {
			t.Fatal(info, err)
		}
		return info
	}
	initial := inspect(sample)
	canonical, err := json.Marshal(sample)
	if err != nil {
		t.Fatal(err)
	}
	var again Submission
	if err = json.Unmarshal(canonical, &again); err != nil || initial != inspect(again) {
		t.Fatal(err)
	}
	for i, change := range []func(*Submission){
		func(s *Submission) { s.Brief = "" },
		func(s *Submission) { s.Checks.Path = "tests/setup.js" },
		func(s *Submission) { s.Checks.Path = "../src/setup.js" },
		func(s *Submission) { s.Checks.Function = "other" },
		func(s *Submission) { s.Checks.Function = "a|setupStatus" },
		func(s *Submission) { s.Files[s.Checks.Path] += strings.Repeat(" ", 3200) },
		func(s *Submission) { s.Checks.Cases = s.Checks.Cases[:1] },
		func(s *Submission) { s.Checks.Cases = append(s.Checks.Cases, s.Checks.Cases[0]) },
		func(s *Submission) { s.Checks.Cases[1].Args = s.Checks.Cases[2].Args },
		func(s *Submission) { s.Checks.Cases[0].Args = nil },
		func(s *Submission) { s.Checks.Cases[0].Expect = Scalar{} },
		func(s *Submission) {
			for i := range s.Checks.Cases {
				s.Checks.Cases[i].Expect = Scalar{Value: true}
			}
		},
		func(s *Submission) { s.Checks.Cases[0].Args[0] = Scalar{Value: strings.Repeat("x", 257)} },
		func(s *Submission) { s.Checks.Cases[0].Args[0] = Scalar{Value: float64(1)} },
		func(s *Submission) { s.Checks.Cases[0].Args[0] = Scalar{Value: int64(1 << 53)} },
	} {
		var broken Submission
		if err := json.Unmarshal(data, &broken); err != nil {
			t.Fatal(err)
		}
		change(&broken)
		if _, err := broken.Prepare(); err == nil {
			t.Fatal("invalid protected checks", i)
		}
	}
	good := Edit{Path: initial.Path, Before: "  if (completed <= required) return \"continue\";\n", After: "  if (completed < required) return \"continue\";\n"}
	if !initial.Allows(sample.Snapshot, []Edit{good}) {
		t.Fatal("valid change blocked")
	}
	for i, bad := range []Edit{
		{good.Path, good.Before, good.Before},
		{"src/other.js", good.Before, good.After},
		{good.Path, "completed <=", "completed <"},
		{good.Path, good.Before, "\n" + good.After},
		{good.Path, good.Before, "  if (completed < required)\n    return 'continue';\n"},
		{good.Path, good.Before, "  return 1;\u2028return 2;\n"},
		{good.Path, good.Before, "  function replacement(){};\n"},
		{good.Path, good.Before, "  if (completed < required) return 1;"},
	} {
		if initial.Allows(sample.Snapshot, []Edit{bad}) {
			t.Fatal("invalid edit", i)
		}
	}
	if initial.Allows(sample.Snapshot, []Edit{good, good}) {
		t.Fatal("multiple edits")
	}
}
func TestScalarExamples(t *testing.T) {
	for _, s := range []string{"null", "1.2", "[]", "{}", "1e4", "-9007199254740992", "9007199254740992", "0.1", "1.0", `"a\u0000b"`} {
		var x Scalar
		if err := json.Unmarshal([]byte(s), &x); err == nil {
			t.Fatal("accepted", s)
		}
	}
	for _, s := range []string{"true", "false", "0", "-9007199254740991", "9007199254740991", `"é"`, `""`} {
		var x Scalar
		if err := json.Unmarshal([]byte(s), &x); err != nil {
			t.Fatal(s, err)
		}
		data, err := json.Marshal(x)
		if err != nil || string(data) != s {
			t.Fatal("not lossless", s, string(data), err)
		}
	}
}

func TestReadExactFunctionPatch(t *testing.T) {
	for _, end := range []string{"\r\n", "\n", ""} {
		for _, after := range []string{"", "  return x + 1;" + end} {
			x := "  return x;" + end
			src := Snapshot{Name: "example", Files: map[string]string{"src/rule.js": "function add(x){\n" + x}}
			info := CheckInfo{Path: "src/rule.js"}
			edit := Edit{info.Path, x, after}
			next, diff, err := src.Apply([]Edit{edit})
			if err != nil {
				t.Fatal(err)
			}
			read, target, err := info.ReadPatch(src, diff)
			if err != nil || edit != read || target.Hash() != next.Hash() {
				t.Fatalf("expected exact bytes %q: %v", diff, err)
			}
			for _, bad := range []string{
				diff + "\n", strings.Replace(diff, "@@ ", "@@ -2,5 ", 1), diff + diff,
				strings.Replace(diff, "a/src/rule.js", "a/not-approved.js", 1),
				strings.Replace(diff, "function add", "function subtract", 1),
				strings.Replace(diff, "return x;", "return z;", 1),
				"prefix" + diff, strings.TrimSuffix(diff, "\n"),
			} {
				if _, _, err := info.ReadPatch(src, bad); err == nil {
					t.Fatal("unapproved patch", bad)
				}
			}
		}
	}
}
