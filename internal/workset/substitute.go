package workset

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"

	"github.com/eoisa/isa-harness/internal/project"
)

var errTrial = errors.New("provide explicit JavaScript examples with the original entry point and the exact declared helpers in order")
var errRepeated = errors.New("additional examples must be distinct from the original suite and any private owner checks")

// CheckTemplate authorizes one program substitution. The supplied corpus
// describes the original program. Never accept a replacement file or a
// new set of examples from a model. Parse has already proved that the
// template itself has no repeated inputs.
func (p *Prepared) CheckTemplate(base project.Snapshot, suite *project.FunctionChecks, private []project.FunctionCase) error {
	if p == nil || p.manifest.Matrix != "" || p.manifest.Engine != "" || suite == nil ||
		p.manifest.Path != suite.Path || p.manifest.Function != suite.Function {
		return errTrial
	}
	if _, err := suite.Inspect(base); err != nil {
		return errTrial
	}
	entry, err := p.Checks(1)
	if err != nil || !slices.Equal(entry.Helpers, suite.Helpers) {
		return errTrial
	}
	// A snapshot may also carry product data. Only the exact declared
	// program is eligible for the new team, including unchanged helpers.
	for path, content := range p.source.Files {
		if base.Files[path] != content {
			return errTrial
		}
	}
	// Canonical integer zero, string escapes and argument order have the
	// same interpretation here as at corpus registration. Keep only the
	// small original suites in this index, even with a million extra cases.
	used := make(map[string]bool, len(suite.Cases)+len(private))
	for _, cases := range [][]project.FunctionCase{suite.Cases, private} {
		for _, c := range cases {
			key, err := json.Marshal(c.Args)
			if err != nil || used[string(key)] {
				return errRepeated
			}
			used[string(key)] = true
		}
	}
	for n := 1; n <= p.manifest.Jobs; n++ {
		checks, err := p.Checks(n)
		if err != nil {
			return errTrial
		}
		for _, c := range checks.Cases {
			key, err := json.Marshal(c.Args)
			if err != nil || used[string(key)] {
				return errRepeated
			}
		}
	}
	return nil
}

// Substitute materializes the program under review. Only trusted
// callers that have independently recovered the delivered edits can
// choose the replacement. Re-run the ordinary bounded parser so that
// the result can be checked with all existing corpus tools.
func (p *Prepared) Substitute(delivered project.Snapshot) (*Prepared, error) {
	if p == nil || p.manifest.Matrix != "" || p.manifest.Engine != "" {
		return nil, errTrial
	}
	m := p.manifest
	s := p.Source()
	entry, err := p.Checks(1)
	if err != nil || len(s.Files) != 1+m.HelperCount || len(entry.Helpers) != m.HelperCount {
		return nil, errTrial
	}
	changed := false
	for path, original := range s.Files {
		code := delivered.Files[path]
		if code == "" || len(code) > 3200 {
			return nil, errTrial
		}
		changed = changed || code != original
		s.Files[path] = code
	}
	if !changed {
		return nil, errTrial
	}
	d := Definition{Snapshot: s, Helpers: entry.Helpers, Path: m.Path, Function: m.Function, Provenance: m.Provenance, Authorized: true, Jobs: m.Jobs, Cases: m.Cases}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	if err := enc.Encode(d); err != nil {
		return nil, errTrial
	}
	for n := 1; n <= m.Jobs; n++ {
		checks, err := p.Checks(n)
		if err != nil || enc.Encode(Group{Cases: checks.Cases}) != nil || buf.Len() > MaxBytes {
			return nil, errTrial
		}
	}
	next, err := Parse(&buf)
	if err != nil || next.manifest.Digest == m.Digest || next.manifest.Program == m.Program {
		return nil, errTrial
	}
	for n := 1; n <= m.Jobs; n++ {
		before, _ := p.Entry(n)
		after, ok := next.Entry(n)
		if !ok || before != after {
			return nil, errTrial
		}
	}
	return next, nil
}
