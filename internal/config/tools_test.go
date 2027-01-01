package config

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/eoisa/ensemble/internal/core"
)

func TestCatalogPins(t *testing.T) {
	c := hosted()
	w := &c.Workspaces[0]
	original := c.Installation()[0]
	spec := func() Tool { return ActivationExample("/opt/ensemble/activation.wasm", strings.Repeat("a", 64)) }
	w.Tools = []Tool{spec()}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	grant := w.ToolCatalog()[0]
	b, err := json.Marshal(grant)
	if err != nil || strings.Contains(string(b), w.Tools[0].Program) {
		t.Fatal("host path in API")
	}
	enabled := c.Installation()[0]
	if enabled.Digest == original.Digest || enabled.Binding == original.Binding {
		t.Fatal("catalog not bound")
	}
	w.Tools[0].Program = "/opt/ensemble/alternate.wasm"
	moved := c.Installation()[0]
	if moved.Digest == enabled.Digest || moved.Binding == enabled.Binding || w.ToolCatalog()[0].ID != grant.ID {
		t.Fatal("host path should bind deployment, not public program identity")
	}
	for _, change := range []func(p *core.ToolSpec){
		func(p *core.ToolSpec) { p.Fields[0] = "different" },
		func(p *core.ToolSpec) { p.Files[0] = "other.csv" },
		func(p *core.ToolSpec) { p.Roles = []string{"researcher"} },
		func(p *core.ToolSpec) { p.Purpose = "Measure something else" },
		func(p *core.ToolSpec) { p.Snapshot = "other_version" },
		func(p *core.ToolSpec) { p.Source = strings.Repeat("b", 64) },
		func(p *core.ToolSpec) { p.Module = strings.Repeat("c", 64) },
	} {
		w.Tools[0] = spec()
		change(&w.Tools[0].Spec)
		if c.Validate() != nil || w.ToolCatalog()[0].ID == grant.ID {
			t.Fatal("changed public authority did not change grant")
		}
		if _, err = w.SelectTools([]string{grant.ID}); err == nil {
			t.Fatal("accepted obsolete approval")
		}
	}
	for _, change := range []func(p *Tool){
		func(p *Tool) { p.Program = "tool.wasm" },
		func(p *Tool) { p.Program = "/opt/ensemble/../tool.wasm" },
		func(p *Tool) { p.Spec.Files = []string{"../events.csv"} },
		func(p *Tool) { p.Spec.Files = []string{"secret.txt"} },
		func(p *Tool) { p.Spec.Files = nil },
		func(p *Tool) { p.Spec.Fields = []string{"same", "same"} },
		func(p *Tool) { p.Spec.Fields = []string{"a raw result"} },
		func(p *Tool) { p.Spec.Roles = []string{"reviewer"} },
		func(p *Tool) { p.Spec.Roles = []string{"lead", "lead"} },
		func(p *Tool) { p.Spec.Key = " Upper!" },
		func(p *Tool) { p.Spec.Purpose = "arbitrary\ntext" },
		func(p *Tool) { p.Spec.Source = "a" },
	} {
		w.Tools[0] = spec()
		change(&w.Tools[0])
		if c.Validate() == nil {
			t.Fatal("invalid configuration", w.Tools[0])
		}
	}
	w.Tools = []Tool{spec(), spec()}
	if c.Validate() == nil {
		t.Fatal("ambiguous key")
	}
}
