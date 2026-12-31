package workset

import (
	"bytes"
	"encoding/json"
	"errors"

	"github.com/eoisa/isa-harness/internal/project"
)

var errTrial = errors.New("provide a plain JavaScript corpus for the selected original file and function, without helpers")
var errRepeated = errors.New("additional examples must be distinct from the original suite and any private owner checks")

// CheckTemplate authorizes one file substitution. The supplied corpus
// describes the original program. Never accept a replacement file or a
// new set of examples from a model. Parse has already proved that the
// template itself has no repeated inputs.
func (p *Prepared) CheckTemplate(base project.Snapshot, suite *project.FunctionChecks, private []project.FunctionCase) error {
	if p == nil || p.manifest.Matrix != "" || p.manifest.Engine != "" || suite == nil ||
		len(suite.Helpers) > 0 || p.manifest.Path != suite.Path || p.manifest.Function != suite.Function ||
		base.Files[suite.Path] != p.source.Files[suite.Path] {
		return errTrial
	}
	if _, err := suite.Inspect(base); err != nil {
		return errTrial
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
	code := delivered.Files[m.Path]
	if code == "" || len(code) > 3200 || code == s.Files[m.Path] {
		return nil, errTrial
	}
	s.Files[m.Path] = code
	d := Definition{Snapshot: s, Path: m.Path, Function: m.Function, Provenance: m.Provenance, Authorized: true, Jobs: m.Jobs, Cases: m.Cases}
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
