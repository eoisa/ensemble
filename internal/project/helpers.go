package project

import (
	"errors"
	"regexp"
	"strings"
)

// FunctionTarget declares a supplementary file, evaluated before the entry
// point and in the listed order. Only the entry point receives test cases.
type FunctionTarget struct {
	Path     string `json:"path"`
	Function string `json:"function"`
}

func (c *FunctionChecks) validateHelpers(s Snapshot) error {
	if len(c.Helpers) > 3 {
		return errors.New("use at most three helper files")
	}
	paths := map[string]bool{strings.ToLower(c.Path): true}
	names := map[string]bool{c.Function: true}
	for _, target := range c.Helpers {
		path := strings.ToLower(target.Path)
		if paths[path] || names[target.Function] {
			return errors.New("use a distinct function name and file for each helper")
		}
		paths[path] = true
		names[target.Function] = true
		text, ok := s.Files[target.Path]
		if !ok || !Modifiable(target.Path) || !strings.HasSuffix(target.Path, ".js") || !jsName.MatchString(target.Function) || len(text) > 3200 || strings.Count(text, "\n") > 100 ||
			!regexp.MustCompile("(?m)^[ \\t]*function[ \\t]+"+regexp.QuoteMeta(target.Function)+"[ \\t]*\\(").MatchString(text) {
			return errors.New("each helper must name a declared function in an editable JavaScript file of at most 3,200 bytes and 100 line breaks")
		}
	}
	return nil
}

// Target returns a path-specific edit boundary. The digest and count
// continue to refer to the whole end-to-end suite.
func (c CheckInfo) Target(path string, helpers []FunctionTarget) (CheckInfo, bool) {
	if path != "" && path == c.Path {
		return c, true
	}
	for _, f := range helpers {
		if f.Path == path && path != "" {
			c.Path, c.Function = f.Path, f.Function
			return c, true
		}
	}
	return CheckInfo{}, false
}

func (c CheckInfo) AllowsFiles(s Snapshot, helpers []FunctionTarget, edits []Edit) bool {
	if c.PairStatements {
		if len(helpers) > 0 || len(edits) != 1 {
			return false
		}
		if c.permitsPair(s, edits[0]) {
			return true
		}
	}
	if len(edits) < 1 || len(edits) > 1+len(helpers) || len(helpers) > 3 {
		return false
	}
	seen := map[string]bool{}
	for i, edit := range edits {
		target, ok := c.Target(edit.Path, helpers)
		if !ok || seen[edit.Path] || i > 0 && edits[i-1].Path >= edit.Path || !target.Allows(s, []Edit{edit}) {
			return false
		}
		seen[edit.Path] = true
	}
	return true
}

// ReadFiles never opens a path from the patch. Parse each section with the
// bounded statement parser, then re-render the complete candidate.
func (c CheckInfo) ReadFiles(s Snapshot, helpers []FunctionTarget, diff string) ([]Edit, Snapshot, error) {
	invalid := errors.New("expected the exact exported function patch for these files")
	if len(diff) > 128<<10 || !strings.HasPrefix(diff, "--- a/") {
		return nil, Snapshot{}, invalid
	}
	rest := diff
	var edits []Edit
	for rest != "" {
		if len(edits) > len(helpers) || len(helpers) > 3 {
			return nil, Snapshot{}, invalid
		}
		section := rest
		rest = ""
		if i := strings.Index(section, "\n--- a/"); i >= 0 {
			rest = section[i+1:]
			section = section[:i+1]
		}
		path, _, ok := strings.Cut(strings.TrimPrefix(section, "--- a/"), "\n")
		target, allowed := c.Target(path, helpers)
		if !ok || !allowed {
			return nil, Snapshot{}, invalid
		}
		edit, _, err := target.ReadPatch(s, section)
		if err != nil {
			return nil, Snapshot{}, err
		}
		edits = append(edits, edit)
	}
	if !c.AllowsFiles(s, helpers, edits) {
		return nil, Snapshot{}, invalid
	}
	next, canonical, err := s.Apply(edits)
	if err != nil || canonical != diff {
		return nil, Snapshot{}, invalid
	}
	return edits, next, nil
}
