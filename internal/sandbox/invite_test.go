package sandbox

import (
	"os"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/fixture"
	"github.com/eoisa/isa-harness/internal/project"
)

func TestIsolatedInvitationChecker(t *testing.T) {
	path := os.Getenv("ISA_TEST_INVITE_MODULE")
	if path == "" || testing.Short() {
		t.Skip("use make checker")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s := fixture.Source()
	profile := config.Sandbox{TestProgress: true, Module: path, Digest: core.Digest(b), Snapshot: s.ID}
	for _, example := range []struct {
		name, after string
		want        bool
	}{
		{"remove", "", true},
		{"alternative", "  if (returnedFromSignIn) return invite.workspace;\n", true},
		{"wrong destination", "  if (returnedFromSignIn) return 'elsewhere';\n", false},
		{"permission weakening", "", false},
		{"invalid syntax", "  invalid javascript ?? \n", false},
	} {
		t.Run(example.name, func(t *testing.T) {
			edits := fixture.Patch()
			edits[0].After = example.after
			if example.name == "permission weakening" {
				edits = []project.Edit{{Path: fixture.File, Before: s.Files[fixture.File], After: "function enterWorkspace(user, invite) { return invite ? invite.workspace : user.defaultWorkspace; }\n"}}
			}
			candidate, _, err := s.Apply(edits)
			if err != nil {
				t.Fatal(err)
			}
			job := core.Job{Task: core.Task{Role: "verifier", Grant: core.Grant{Verify: true}}, Snapshot: s, Artifacts: []core.Artifact{{Base: s.Hash(), Hash: candidate.Hash(), Edits: edits}}}
			got := Verify(t.Context(), profile, job)
			if got.Failure != "" || got.Action.Kind != "verdict" || got.Verified != example.want ||
				example.want && !strings.Contains(got.Action.Text, "Baseline 78/84 · Candidate 84/84") {
				t.Fatalf("incorrect verdict %+v", got)
			}
			for _, capture := range got.Tests {
				if (example.name == "invalid syntax") != capture.Empty() {
					t.Fatal("expected progress exactly on fully completed suites")
				}
			}
			if example.name == "remove" {
				untracked := profile
				untracked.TestProgress = false
				ret := Verify(t.Context(), untracked, job)
				if !ret.Verified || !ret.Tests[0].Empty() || !ret.Tests[1].Empty() {
					t.Fatal("an unapproved checker emitted evidence")
				}
			}
			t.Log(got.Action.Text)
		})
	}
}
