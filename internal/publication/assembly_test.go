package publication

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
)

func TestConnectedJointChange(t *testing.T) { runConnectedMission(t, "joint") }

// Model and GitHub replies are scripted. Choose actions using only the
// data visible in the actual model prompts. The checker runs in WASI.
func (s *modelPeers) coordinate(v turn) core.Action {
	switch v.Role {
	case "lead":
		switch s.turns["lead"] {
		case 1:
			return core.Action{Kind: "fork", Text: "I’ll treat losing the invitation during sign-in as the reversible issue to fix.", Team: []core.Assignment{
				{Role: "coordinator", Name: "Entry", Goal: "entry.json"},
				{Role: "coordinator", Name: "Return", Goal: "resume.json"},
			}}
		case 2:
			paths := map[string]string{}
			checked := map[string]bool{}
			for _, a := range v.Evidence {
				if a.Kind == "patch" && len(a.Paths) == 1 {
					paths[a.Paths[0]] = a.ID
				}
				if a.Kind == "verdict" && !a.Passed && strings.Contains(a.Body, "Baseline 7/10 · Candidate 8/10") {
					checked[a.Verifies] = true
				}
			}
			ids := []string{paths["resume.json"], paths["entry.json"]}
			if len(v.Children) != 2 || len(paths) != 2 || !checked[ids[0]] || !checked[ids[1]] {
				s.t.Fatal("no two checked patches", paths, checked)
			}
			return core.Action{Kind: "integrate", Text: "Capture and resume must change together for the same invitation.", Parts: ids}
		case 3:
			var approved string
			for _, a := range v.Evidence {
				if a.Kind == "verdict" && a.Passed && strings.Contains(a.Body, "Baseline 7/10 · Candidate 10/10") {
					approved = a.Verifies
				}
			}
			for _, a := range v.Evidence {
				if a.Kind == "patch" && a.ID == approved && len(a.Parts) == 2 && slices.Equal(a.Paths, []string{"entry.json", "resume.json"}) {
					s.selected = approved
					return core.Action{Kind: "deliver", Artifact: a.ID, Text: "The combined policy passed all ten protected checks."}
				}
			}
		}
	case "coordinator":
		if len(v.Children) == 0 {
			return core.Action{Kind: "fork", Team: []core.Assignment{{Role: "builder", Name: "Policy", Goal: v.Assignment}}}
		}
		return core.Action{Kind: "report", Text: "The stage is repaired. Check that the other stage is also enabled."}
	case "builder":
		if len(v.History) == 0 {
			return core.Action{Kind: "read", Path: v.Assignment}
		}
		if !strings.Contains(v.History[0], "false") {
			s.t.Fatal("missing policy")
		}
		return core.Action{Kind: "patch", Text: "Enable the missing policy while keeping the access gate.", Edits: []project.Edit{{Path: v.Assignment, Before: "false", After: "true"}}}
	}
	s.t.Fatalf("unexpected %s turn %d", v.Role, s.turns[v.Role])
	return core.Action{}
}

func verifyCombined(t *testing.T, s *core.Store, p core.Principal, src project.Snapshot, d core.Detail) {
	t.Helper()
	var exported core.PatchExport
	if err := s.View(t.Context(), p, func(tx *core.Tx) error { var err error; exported, err = tx.SelectedPatch(d.Mission.ID); return err }); err != nil {
		t.Fatal(err)
	}
	artifacts := map[string]core.Artifact{}
	for _, a := range d.Artifacts {
		artifacts[a.ID] = a
	}
	combined, proof := artifacts[exported.Candidate], artifacts[exported.Verdict]
	if !proof.Passed || proof.Verifies != combined.ID || len(combined.Parts) != 2 || len(combined.Edits) != 0 || strings.Count(combined.Body, "--- a/") != 2 || combined.Body != exported.Diff {
		t.Fatal("missing integrated proof")
	}
	for _, link := range combined.Parts {
		old, v := artifacts[link.Patch], artifacts[link.Verdict]
		if old.Kind != "patch" || old.Author == combined.Author || v.Verifies != old.ID || v.Passed || v.Author == proof.Author || v.Hash == proof.Hash {
			t.Fatal("invalid source proof", link)
		}
	}
	for _, e := range d.Effects {
		if e.Verdict != proof.ID {
			t.Fatal("a component verdict authorized publication")
		}
	}
	// Apply the export in a disposable directory and compare each resulting
	// file to the exact content the repository transport accepted.
	dir := t.TempDir()
	for name, content := range src.Files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("git", "apply", "-")
	cmd.Dir, cmd.Stdin = dir, strings.NewReader(exported.Diff)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git apply %s %v", b, err)
	}
	for name, content := range src.Files {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || string(b) != strings.Replace(content, "false", "true", 1) {
			t.Fatalf("unexpected result for %q", name)
		}
	}
	t.Log("Two incomplete policies (8/10 each) jointly passed 10/10 after an independent baseline of 7/10. Both files reached one scripted PR and its issue. Git applied the selected patch.")
}
