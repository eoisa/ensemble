package sandbox

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
)

func TestOwnerExamplesStartup(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, raw []byte) string {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, raw, 0600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	// No executable is run. Startup checks the pin and suite format;
	// make hosted-holdout uses the actual guest and imported Git snapshot.
	module := []byte("pinned sample bytes")
	raw, err := os.ReadFile("../../examples/setup.json")
	if err != nil {
		t.Fatal(err)
	}
	var sub project.Submission
	if err = json.Unmarshal(raw, &sub); err != nil {
		t.Fatal(err)
	}
	contract := FunctionContract{Version: contractVersion, Checker: core.Digest(module), Review: strings.Repeat("a", 64), Program: strings.Repeat("b", 64), Tests: *sub.Checks}
	private, err := json.Marshal(contract)
	if err != nil {
		t.Fatal(err)
	}
	valid := `{"path":"src/setup.js","function":"setupStatus","groups":[{"name":"new","cases":[{"args":[41231,41231],"expect":"ready"},{"args":[4,41231],"expect":"continue"}]}]}`
	h := config.HoldoutPin{File: write("extra", []byte(valid)), SHA256: core.Digest([]byte(valid))}
	c := config.Sandbox{Module: write("module", module), Digest: contract.Checker, Snapshot: "src_owner", TestProgress: true,
		Function: &config.FunctionPin{File: write("protected", private), SHA256: core.Digest(private), Review: contract.Review, Holdout: &h}}
	if err := Validate(c); err != nil {
		t.Fatal(err)
	}
	deny := func(label string) {
		t.Helper()
		if err := Validate(c); !errors.Is(err, errContract) {
			t.Fatal(label, err)
		}
	}
	h.File = filepath.Join(dir, "missing")
	deny("missing")
	if err := os.Symlink(filepath.Join(dir, "extra"), h.File); err != nil {
		t.Fatal(err)
	}
	deny("symlink")
	h.File = write("altered", []byte(valid+" "))
	deny("changed bytes")
	duplicate, err := json.Marshal(contract.Tests.Cases[0].Args)
	if err != nil {
		t.Fatal(err)
	}
	for label, data := range map[string]string{
		"wrong function": strings.Replace(valid, "setupStatus", "alternate", 1),
		"reused input":   strings.Replace(valid, "[41231,41231]", string(duplicate), 1),
		"duplicate":      strings.Replace(valid, "[41231,41231]", "[4,41231]", 1),
		"one outcome":    strings.Replace(valid, "ready", "continue", 1),
		"overrides":      strings.Replace(valid, "{\"path\"", "{\"helpers\":[],\"path\"", 1),
		"malformed":      "{}",
		"oversized":      valid + strings.Repeat(" ", 128<<10),
	} {
		h.File = write("bad", []byte(data))
		h.SHA256 = core.Digest([]byte(data))
		deny(label)
	}
}
