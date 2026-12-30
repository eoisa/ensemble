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
