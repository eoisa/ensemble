package workset

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/project"
)

func TestTrialHelperBoundaries(t *testing.T) {
	header, cases, _ := strings.Cut(sample(t, 3, 4), "\n")
	var original Definition
	if err := json.Unmarshal([]byte(header), &original); err != nil {
		t.Fatal(err)
	}
	original.Helpers = []project.FunctionTarget{{Path: "left.js", Function: "left"}, {Path: "right.js", Function: "right"}}
	original.Files["left.js"] = "function left(n) { return n; }\nfunction rename(n) { return n; }\n"
	original.Files["right.js"] = "function right(n) { return left(n); }\n"
	original.Files[original.Path] = strings.Replace(original.Files[original.Path], "active + invited", "right(active) + invited", 1)
	parse := func(change func(*Definition)) (*Prepared, error) {
		d := original
		d.Files = maps.Clone(d.Files)
		d.Helpers = slices.Clone(d.Helpers)
		if change != nil {
			change(&d)
		}
		b, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		return Parse(strings.NewReader(string(b) + "\n" + cases))
	}
	template, err := parse(nil)
	if err != nil {
		t.Fatal(err)
	}
	m := template.Manifest()
	base := template.Source()
	if m.HelperCount != 2 || m.Program != base.Hash() || !maps.Equal(base.Files, original.Files) {
		t.Fatal("missing files", m)
	}
	base.Files["private.txt"] = "not part of checks"
	checks, _ := template.Checks(1)
	checks.Cases = nil
	for _, n := range []int64{501, 502} {
		checks.Cases = append(checks.Cases, project.FunctionCase{Args: []project.Scalar{{Value: n}, {Value: int64(1)}, {Value: int64(0)}}, Expect: project.Scalar{Value: n - 1}})
	}
	if err := template.CheckTemplate(base, checks, nil); err != nil {
		t.Fatal(err)
	}
	for label, change := range map[string]func(*Definition){
		"alias":   func(d *Definition) { d.Helpers[0].Function = "rename" },
		"order":   func(d *Definition) { slices.Reverse(d.Helpers) },
		"content": func(d *Definition) { d.Files["right.js"] += "\n" },
		"omitted": func(d *Definition) { delete(d.Files, "right.js"); d.Helpers = d.Helpers[:1] },
	} {
		value, err := parse(change)
		if err != nil || value.Manifest().Digest == m.Digest || !errors.Is(value.CheckTemplate(base, checks, nil), errTrial) {
			t.Fatal("approved a different program", label, err)
		}
	}
	for label, change := range map[string]func(*Definition){
		"extra file":      func(d *Definition) { d.Files["memo.js"] = "function memo(){}" },
		"missing":         func(d *Definition) { delete(d.Files, "right.js") },
		"duplicate":       func(d *Definition) { d.Helpers[0] = d.Helpers[1] },
		"entry collision": func(d *Definition) { d.Helpers[0].Function = d.Function },
		"matrix":          func(d *Definition) { d.Matrix = &Matrix{} },
	} {
		if _, err := parse(change); err == nil {
			t.Fatal("malformed definition", label)
		}
	}
	invalid := template.Source()
	delete(invalid.Files, "left.js")
	if _, err := template.Substitute(invalid); err == nil {
		t.Fatal("omitted helper")
	}
	if _, err := template.Substitute(base); err == nil {
		t.Fatal("unrelated change")
	}
	// The fix may live entirely in a dependency.
	base.Files["left.js"] += "\n"
	changed, err := template.Substitute(base)
	if err != nil {
		t.Fatal(err)
	}
	if changed.Manifest().Program == m.Program || changed.Manifest().Digest == m.Digest || len(changed.Source().Files) != 3 || changed.Source().Files["left.js"] != base.Files["left.js"] || template.Source().Hash() != m.Program {
		t.Fatal("failed to isolate program versions")
	}
	c, _ := changed.Checks(2)
	c.Helpers[0].Function = "replace"
	for n := 1; n <= m.Jobs; n++ {
		before, _ := template.Entry(n)
		after, _ := changed.Entry(n)
		inputs, err := changed.Checks(n)
		if err != nil || before != after || !slices.Equal(inputs.Helpers, original.Helpers) {
			t.Fatal("input drift", n)
		}
	}
}
