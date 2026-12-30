package workset

import (
	"errors"
	"strings"

	"github.com/eoisa/isa-harness/internal/policy"
	"github.com/eoisa/isa-harness/internal/project"
)

// A CEL policy is a separate, read-only matrix engine. The file is the
// expression itself and the public name of the Boolean result is allow.
func (t *Table) CompilePolicy(s project.Snapshot) (*policy.Policy, error) {
	m := t.manifest
	if m.Engine != PolicyEngine || !m.ValidSize() || s.Hash() != m.Program || len(s.Files) != 1 ||
		s.Validate() != nil || strings.TrimSpace(s.Brief) == "" || s.Files[m.Path] == "" {
		return nil, errors.New("a policy matrix needs a single reviewed .cel file and an allow decision")
	}
	names := make([]string, len(t.spec.Axes))
	for i, a := range t.spec.Axes {
		names[i] = a.Name
	}
	return policy.Compile(s.Files[m.Path], names, t.spec.Allow)
}

// A completed page's request must belong to this exact verified table.
func (t *Table) PolicyKey() string {
	if t.manifest.Engine != PolicyEngine {
		return ""
	}
	return t.manifest.Program + ":" + t.manifest.Matrix
}
