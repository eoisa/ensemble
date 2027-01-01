package project

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestNamedModuleEntry(t *testing.T) {
	source := "function complete(steps, goal) {\n  return steps >= goal;\n}\n"
	for _, prefix := range []string{"export ", "\n\r\texport   ", "export\t"} {
		original := prefix + source
		s, ok := ModuleEntry(original, "complete")
		if !ok || s != source {
			t.Fatalf("missing export %q", prefix)
		}
		if got, ok := ModuleEntry(original, "other"); ok || got != original {
			t.Fatal("different binding accepted")
		}
	}
	for _, prefix := range []string{"", "export default ", "export", "export async ", "// export ", "import 'other';\nexport ", "/*export ", "xexport "} {
		if _, ok := ModuleEntry(prefix+source, "complete"); ok {
			t.Fatalf("unsupported form %q", prefix)
		}
	}
	var s Submission
	raw, err := os.ReadFile("../../examples/setup.json")
	if err != nil || json.Unmarshal(raw, &s) != nil {
		t.Fatal("setup example")
	}
	before, err := s.Checks.Inspect(s.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	hash := s.Snapshot.Hash()
	s.Files[before.Path] = "export " + s.Files[before.Path]
	after, err := s.Checks.Inspect(s.Snapshot)
	if err != nil || before != after || hash == s.Snapshot.Hash() {
		t.Fatal("changed the suite or lost the module header", err)
	}
	header, _, _ := strings.Cut(s.Files[before.Path], "\n")
	if after.Allows(s.Snapshot, []Edit{{Path: after.Path, Before: header + "\n", After: "return true;\n"}}) {
		t.Fatal("can edit export")
	}
	s.Checks.Helpers = []FunctionTarget{{Path: "helper.js", Function: "helper"}}
	s.Files["helper.js"] = "function helper() {return true;}\n"
	if _, err = s.Checks.Inspect(s.Snapshot); err == nil {
		t.Fatal("module resolved other helpers")
	}
}
