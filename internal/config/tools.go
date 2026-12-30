package config

import (
	"errors"
	"path/filepath"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/fixture"
	"github.com/eoisa/isa-harness/internal/project"
)

type Tool struct {
	Program string        `json:"program"`
	Spec    core.ToolSpec `json:"spec"`
}

// ToolCatalog deliberately omits host paths. Presence in the catalog
// does not opt a mission into using the program.
func (w Workspace) ToolCatalog() []core.ToolGrant {
	catalog := make([]core.ToolGrant, len(w.Tools))
	for i, p := range w.Tools {
		catalog[i] = core.ToolGrant{ToolSpec: p.Spec, ID: p.Spec.Digest()}
	}
	return catalog
}

func (w Workspace) Tool(id string) (Tool, bool) {
	for _, p := range w.Tools {
		if p.Spec.Digest() == id {
			return p, true
		}
	}
	return Tool{}, false
}

func (w Workspace) ValidateTools() error {
	if len(w.Tools) > 32 {
		return errors.New("limit the catalog to 32 analysis tools")
	}
	keys := map[string]bool{}
	for _, p := range w.Tools {
		if !p.Spec.Valid() || keys[p.Spec.Key] || !filepath.IsAbs(p.Program) || p.Program != filepath.Clean(p.Program) || !project.SafeText(p.Program, 1024) {
			return errors.New("use unique analysis tool keys, pinned programs and exact source scopes")
		}
		keys[p.Spec.Key] = true
	}
	return nil
}

func (w Workspace) SelectTools(ids []string) ([]core.ToolSpec, error) {
	if len(ids) > core.MaxTools {
		return nil, core.ErrDenied
	}
	var out []core.ToolSpec
	for _, id := range ids {
		p, ok := w.Tool(id)
		if !ok {
			return nil, core.ErrDenied
		}
		out = append(out, p.Spec)
	}
	return out, nil
}

// ActivationExample describes only the synthetic built-in project. It
// does not modify a deployment or grant a mission access to the program.
func ActivationExample(program, digest string) Tool {
	src := fixture.Source()
	return Tool{Program: program, Spec: core.ToolSpec{
		Key: "activation", Purpose: "Count missed first projects in 24 hours and activation rates for direct and invitation signups. Rates are basis points, rounded down.",
		Snapshot: src.ID, Source: src.Hash(), Module: digest,
		Roles: []string{"lead", "analyst"}, Files: []string{"events.csv"},
		Fields: []string{"direct_signups", "direct_missed", "direct_rate_bps", "invitation_signups", "invitation_missed", "invitation_rate_bps"},
	}}
}
