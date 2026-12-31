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
	first, second, expected := "entry.json", "resume.json", "Baseline 7/10 · Candidate 10/10"
	if s.portfolio {
		first, second, expected = "examples/intake/destination.js", "examples/intake/invitation.js", "Baseline 23/48 · Candidate 48/48"
	}
	switch v.Role {
	case "lead":
		switch s.turns["lead"] {
		case 1:
			return core.Action{Kind: "fork", Text: "I’ll treat losing the invitation during sign-in as the reversible issue to fix.", Team: []core.Assignment{
				{Role: "coordinator", Name: "Entry", Goal: first},
				{Role: "coordinator", Name: "Return", Goal: second},
			}}
		case 2:
			paths := map[string]string{}
			checked := map[string]bool{}
			for _, a := range v.Evidence {
				if a.Kind == "patch" && len(a.Paths) == 1 {
					paths[a.Paths[0]] = a.ID
				}
				if a.Kind == "verdict" && !a.Passed && (!s.portfolio && strings.Contains(a.Body, "Baseline 7/10 · Candidate 8/10") ||
					s.portfolio && (strings.Contains(a.Body, "Baseline 23/48 · Candidate 47/48") || strings.Contains(a.Body, "Baseline 23/48 · Candidate 24/48"))) {
					checked[a.Verifies] = true
				}
			}
			ids := []string{paths[second], paths[first]}
			if len(v.Children) != 2 || len(paths) != 2 || !checked[ids[0]] || !checked[ids[1]] {
				s.t.Fatal("no two checked patches", paths, checked)
			}
			return core.Action{Kind: "integrate", Text: "Capture and resume must change together for the same invitation.", Parts: ids}
		case 3:
			var approved string
			for _, a := range v.Evidence {
				if a.Kind == "verdict" && a.Passed && strings.Contains(a.Body, expected) {
					approved = a.Verifies
				}
			}
			for _, a := range v.Evidence {
				if a.Kind == "patch" && a.ID == approved && len(a.Parts) == 2 && slices.Equal(a.Paths, []string{first, second}) {
					s.selected = approved
					return core.Action{Kind: "deliver", Artifact: a.ID, Text: "The combined policy passed every protected check."}
				}
			}
		}
	case "coordinator":
		if len(v.Children) == 0 {
			action := core.Action{Kind: "fork", Team: []core.Assignment{{Role: "builder", Name: "Policy", Goal: v.Assignment}}}
			if s.portfolio {
				action.Targets = map[string]string{"Policy": v.Assignment}
			}
			return action
		}
		return core.Action{Kind: "report", Text: "The stage is repaired. Check that the other stage is also enabled."}
	case "builder":
		if len(v.History) == 0 {
			return core.Action{Kind: "read", Path: v.Assignment}
		}
		edit := selectedEdit(v.Assignment)
		if !strings.Contains(v.History[0], strings.TrimSpace(edit.Before)) {
			s.t.Fatal("missing policy")
		}
		return core.Action{Kind: "patch", Text: "Enable the missing policy while keeping the access gate.", Edits: []project.Edit{edit}}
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
	if !proof.Passed || proof.Verifies != combined.ID || len(combined.Parts) != 2 || len(combined.Edits) != 0 || strings.Count(combined.Body, "--- a/") != len(src.Files) || combined.Body != exported.Diff {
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
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0700); err != nil {
			t.Fatal(err)
		}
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
		if err != nil || string(b) != updatedFixture(name, content) {
			t.Fatalf("unexpected result for %q", name)
		}
	}
	if d.Mission.DetachedPair {
		if !strings.Contains(proof.Body, "Baseline 20/48 · Candidate 48/48") || len(src.Files) != 1 {
			t.Fatal("missing paired verdict")
		}
		t.Log("Two incomplete statements combined in one file. Independent verifier improved from 20/48 to 48/48. Git applied the verified export.")
	} else if d.Mission.SourceReview != "" {
		if !strings.Contains(proof.Body, "Baseline 23/48 · Candidate 48/48") {
			t.Fatal("expected a complete result for both invitation files")
		}
		partial := []int{}
		for _, link := range combined.Parts {
			v := artifacts[link.Verdict]
			if v.Scores == nil || v.Scores.Baseline != 23 || v.Scores.Total != 48 || !v.Scores.Valid(false) {
				t.Fatal("missing component scores")
			}
			partial = append(partial, v.Scores.Candidate)
		}
		slices.Sort(partial)
		checks, _, _ := strings.Cut(proof.Body, " · checker ")
		if !slices.Equal(partial, []int{24, 47}) || d.Mission.Result != "Verified change to "+strings.Join(src.Paths(), ", ")+".\n"+checks+". Live product impact remains unmeasured. Verified the pull request and issue update." {
			t.Fatal("owner result must use the combined receipt alone", partial, d.Mission.Result)
		}
		t.Log("A 23/48 baseline, two incomplete changes and 48/48 together. Git applied both files from one verified export.")
	} else {
		t.Log("Two incomplete policies (8/10 each) jointly passed 10/10 after an independent baseline of 7/10. Both files reached one scripted PR and its issue. Git applied the selected patch.")
	}
}
