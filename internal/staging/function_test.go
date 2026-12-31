package staging

import (
	"bytes"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/config"
)

func TestFunctionMount(t *testing.T) {
	c, p := example(t)
	profile := c.Workspaces[0].Sandbox
	profile.TestProgress = true
	profile.Function = &config.FunctionPin{File: checksDir + "/private.json", SHA256: strings.Repeat("b", 64), Review: strings.Repeat("d", 64)}
	_ = manifest(t, c, p)
	for _, file := range []string{profile.Module, "/outside/private.json", checksDir + "/sub/private.json", checksDir + "/../private.json", "relative.json"} {
		profile.Function.File = file
		var output bytes.Buffer
		if err := Render(&output, c, p); err == nil || output.Len() > 0 {
			t.Fatal("unsafe function mount", file)
		}
	}
}

func TestOwnerExamplesMount(t *testing.T) {
	c, p := example(t)
	w := &c.Workspaces[0]
	s := w.Sandbox
	w.GitHub = &config.GitHub{TrustedCI: true, Key: "ACME_GITHUB", Snapshot: s.Snapshot, Files: []string{"src/invite.js"}, Checks: map[string]int64{"tests": 1}, Base: "main", Repository: "acme/delivery", BotID: 1, App: 2, Installation: 3, RepoID: 4, Issue: 5, IssueID: 6}
	s.TestProgress = true
	h := &config.HoldoutPin{File: checksDir + "/owner-examples.json", SHA256: strings.Repeat("f", 64)}
	s.Function = &config.FunctionPin{File: checksDir + "/private.json", SHA256: strings.Repeat("b", 64), Review: strings.Repeat("d", 64), Holdout: h}
	_ = manifest(t, c, p)
	for _, file := range []string{"/outside/examples.json", checksDir + "/nested/examples.json", s.Function.File, s.Module, "owner.json"} {
		h.File = file
		var output bytes.Buffer
		if err := Render(&output, c, p); err == nil || output.Len() > 0 {
			t.Fatal("unsafe holdout mount", file)
		}
	}
}
