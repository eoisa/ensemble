package workset

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"

	"github.com/eoisa/isa-harness/internal/project"
)

var errTrial = errors.New("provide JavaScript examples with the original entry point and the exact declared helpers in order, or a single-file JavaScript matrix")
var errRepeated = errors.New("additional examples must be distinct from the original suite and any private owner checks")

// The only allowed replacement is a checked JavaScript program. Matrices
// have one entry point and no helpers. Keep both paths behind the same
// guard even if callers use Substitute independently.
func (p *Prepared) substitutionSpec() (*Matrix, []project.FunctionTarget, []string, error) {
	if p == nil || p.manifest.Engine != "" || len(p.source.Files) != 1+p.manifest.HelperCount {
		return nil, nil, nil, errTrial
	}
	if p.manifest.Matrix != "" {
		matrix := p.Matrix()
		if matrix == nil || p.manifest.HelperCount != 0 || matrix.ObjectInput != p.manifest.ObjectInput {
			return nil, nil, nil, errTrial
		}
		return matrix, nil, matrix.objectFields(), nil
	}
	entry, err := p.Checks(1)
	if err != nil || len(entry.Helpers) != p.manifest.HelperCount || (entry.ObjectFields != nil) != p.manifest.ObjectInput {
		return nil, nil, nil, errTrial
	}
	return nil, entry.Helpers, entry.ObjectFields, nil
}

// CheckTemplate authorizes one program substitution. The supplied corpus
// describes the original program. Never accept a replacement file or a
// new set of examples from a model. Parse has already proved that the
// template itself has no repeated inputs.
func (p *Prepared) CheckTemplate(base project.Snapshot, suite *project.FunctionChecks, private []project.FunctionCase) error {
	matrix, helpers, fields, err := p.substitutionSpec()
	if err != nil || suite == nil || !slices.Equal(fields, suite.ObjectFields) ||
		p.manifest.Path != suite.Path || p.manifest.Function != suite.Function {
		return errTrial
	}
	if _, err := suite.Inspect(base); err != nil {
		return errTrial
	}
	if !slices.Equal(helpers, suite.Helpers) {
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
			if matrix != nil {
				// Every possible tuple in the Cartesian product occurs exactly
				// once. Test membership without materializing the product.
				if len(c.Args) != len(matrix.Axes) {
					return errTrial
				}
				inside := true
				for i, axis := range matrix.Axes {
					if !axis.contains(c.Args[i]) {
						inside = false
						break
					}
				}
				if inside {
					return errRepeated
				}
			}
		}
	}
	if matrix != nil {
		return nil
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
	matrix, helpers, fields, err := p.substitutionSpec()
	if err != nil {
		return nil, errTrial
	}
	m := p.manifest
	s := p.Source()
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
	d := Definition{Snapshot: s, Matrix: matrix, Helpers: helpers, Path: m.Path, Function: m.Function, Provenance: m.Provenance, Authorized: true, Jobs: m.Jobs, Cases: m.Cases}
	if matrix == nil {
		d.ObjectFields = fields
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	if err := enc.Encode(d); err != nil {
		return nil, errTrial
	}
	for n := 1; matrix == nil && n <= m.Jobs; n++ {
		checks, err := p.Checks(n)
		if err != nil || enc.Encode(Group{Cases: checks.Cases}) != nil || buf.Len() > MaxBytes {
			return nil, errTrial
		}
	}
	next, err := Parse(&buf)
	if err != nil || next.manifest.Digest == m.Digest || next.manifest.Program == m.Program {
		return nil, errTrial
	}
	// Apart from the replacement program and its new manifest digest,
	// every field, including the rule, limits and job boundaries, is fixed.
	m.Program, m.Digest = next.manifest.Program, next.manifest.Digest
	if next.manifest != m {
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
