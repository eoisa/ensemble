package project_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/fixture"
	"github.com/eoisa/isa-harness/internal/project"
)

func TestPatchRoundTrip(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Fatal("git is required to verify patch output")
	}
	for _, test := range []struct {
		name  string
		base  project.Snapshot
		edits []project.Edit
	}{
		{"onboarding", fixture.Source(), fixture.Patch()},
		{"terminators", project.Snapshot{Name: "endings", Files: map[string]string{
			"src/a": "a\nb", "src/b": "one\ntwo\n", "src/c": "before", "src/d": "one\r\ntwo\r\n", "src/e": "a\n\n", "src/f": "file\n", "src/g": "🪐\n空",
		}}, []project.Edit{
			{"src/a", "b", "beta\n"}, {"src/b", "two\n", "two"}, {"src/c", "before", "after"},
			{"src/d", "one", "ONE"}, {"src/e", "a", "b"}, {"src/f", "file\n", ""}, {"src/g", "🪐", "🌏"},
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			next, diff, err := test.base.Apply(test.edits)
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			for name, body := range test.base.Files {
				target := filepath.Join(dir, name)
				if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(target, []byte(body), 0600); err != nil {
					t.Fatal(err)
				}
			}
			for _, args := range [][]string{{"apply", "--check", "-"}, {"apply", "-"}} {
				c := exec.CommandContext(t.Context(), "git", args...)
				c.Dir = dir
				c.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GIT_CONFIG_NOSYSTEM=1", "GIT_CEILING_DIRECTORIES=" + filepath.Dir(dir)}
				c.Stdin = strings.NewReader(diff)
				if out, err := c.CombinedOutput(); err != nil {
					t.Fatalf("%v: %s\n%s", err, out, diff)
				}
			}
			for name, want := range next.Files {
				got, err := os.ReadFile(filepath.Join(dir, name))
				if err != nil || string(got) != want {
					t.Errorf("%s got %q want %q (%v)", name, got, want, err)
				}
			}
		})
	}
}

func TestCredentialDirectoryBoundary(t *testing.T) {
	for _, name := range []string{"secrets/production.json", "client/Secret/keys.env", "service/secrets.dev", "a/secret.json", "a/secret.local/config", "secret", "assets/SECRETS", "keys/id_rsa", "keys/id_ed25519", "nested/credentials.local/data", "config/.env.prod", "a/.ssh/key.pub"} {
		if project.Path(name) || project.Modifiable(name) {
			t.Errorf("credential path admitted: %s", name)
		}
	}
	for _, name := range []string{"client/secretary.js", "security/secretsGuide.md", "invite.txt", "secrets_test.go"} {
		if !project.Path(name) {
			t.Errorf("unexpected path rejection: %s", name)
		}
	}
}
