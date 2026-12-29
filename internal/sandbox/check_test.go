package sandbox

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
)

func TestWASI(t *testing.T) {
	if testing.Short() {
		t.Skip("requires Go WASI build")
	}
	path := filepath.Join(t.TempDir(), "checker.wasm")
	build := exec.Command("go", "build", "-o", path, "../../examples/checker")
	build.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm", "CGO_ENABLED=0")
	if b, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	mod, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile("../../examples/snapshot.json")
	if err != nil {
		t.Fatal(err)
	}
	var s project.Snapshot
	if err = json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	s.ID = "demo"
	edits := []project.Edit{{Path: "welcome.json", Before: "false", After: "true"}}
	after, _, err := s.Apply(edits)
	if err != nil {
		t.Fatal(err)
	}
	c := config.Sandbox{Module: path, Digest: core.Digest(mod), Snapshot: s.ID}
	j := core.Job{Task: core.Task{Role: "verifier", Grant: core.Grant{Verify: true}}, Snapshot: s, Artifacts: []core.Artifact{{Base: s.Hash(), Hash: after.Hash(), Edits: edits}}}
	out := Verify(t.Context(), c, j)
	if !out.Verified {
		t.Fatalf("expected proof: %+v", out)
	}
	c.Digest = "changed"
	if Verify(t.Context(), c, j).Verified {
		t.Fatal("mismatched module trusted")
	}
}
