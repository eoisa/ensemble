// Package acceptance validates extra owner examples against one original
// suite. No caller can use this file to extend the approved edit scope.
package acceptance

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
	"github.com/eoisa/isa-harness/internal/strictjson"
)

type Group struct {
	Name   string
	Checks project.FunctionChecks
}

type holdoutFile struct {
	Path     string `json:"path"`
	Function string `json:"function"`
	Groups   []struct {
		Name  string                 `json:"name"`
		Cases []project.FunctionCase `json:"cases"`
	} `json:"groups"`
}

// Parse requires the original checker to match the supplied source.
func Parse(raw []byte, base project.Snapshot, original *project.FunctionChecks) ([]Group, error) {
	if _, err := original.Inspect(base); err != nil {
		return nil, err
	}
	return parse(raw, original)
}

// Validate permits an operator to check a mount before the service
// receives a source snapshot. It never authorizes a patch.
func Validate(raw []byte, original *project.FunctionChecks) error {
	_, err := parse(raw, original)
	return err
}

// Canonical scalar arguments rule out repeated tests even if input JSON
// used alternate whitespace, escapes, or a negative integer zero.
func parse(raw []byte, original *project.FunctionChecks) ([]Group, error) {
	var file holdoutFile
	if err := strictjson.Decode(bytes.NewReader(raw), &file, 128<<10); err != nil {
		return nil, errors.New("invalid owner acceptance file")
	}
	if err := original.ValidateExamples(); err != nil {
		return nil, err
	}
	if file.Path != original.Path || file.Function != original.Function || len(file.Groups) < 1 || len(file.Groups) > 8 {
		return nil, errors.New("provide 1 to 8 groups for the selected file and function")
	}
	var groups []Group
	total := 0
	used := map[string]bool{}
	addInputs := func(cases []project.FunctionCase) error {
		for _, c := range cases {
			args, err := json.Marshal(c.Args)
			if err != nil || used[string(args)] {
				return errors.New("owner acceptance inputs must be unique and separate from the original examples")
			}
			used[string(args)] = true
		}
		return nil
	}
	if err := addInputs(original.Cases); err != nil {
		return nil, err
	}
	names := map[string]bool{}
	for i, g := range file.Groups {
		if !core.ValidID(g.Name) || !project.SafeText(g.Name, 64) || names[g.Name] {
			return nil, errors.New("choose unique short identifiers for owner acceptance groups")
		}
		names[g.Name] = true
		total += len(g.Cases)
		if total > 96 {
			return nil, errors.New("supply at most 96 additional examples in total")
		}
		checks := *original
		checks.Cases = g.Cases
		if err := checks.ValidateExamples(); err != nil {
			return nil, fmt.Errorf("invalid acceptance group %d: %w", i+1, err)
		}
		if err := addInputs(checks.Cases); err != nil {
			return nil, err
		}
		groups = append(groups, Group{Name: g.Name, Checks: checks})
	}
	return groups, nil
}
