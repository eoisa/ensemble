package config

import (
	"encoding/json"
	"errors"
	"strings"
	"unicode"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
)

// ValidateCorrections checks operator authorization without resolving secrets.
func (w Workspace) ValidateCorrections() error {
	g := w.GitHub
	if g == nil || g.RepairLimit == 0 && len(g.RepairHints) == 0 {
		return nil
	}
	if g.RepairLimit < 1 || g.RepairLimit > core.MaxCorrections || len(g.Checks) == 0 || len(g.Checks) > 8 {
		return errors.New("publication corrections require an explicit limit of 1 or 2 and at most eight checks")
	}
	for _, role := range []string{"lead", "builder", "reviewer"} {
		if _, ok := w.Routes[role]; !ok && (role != "reviewer" || g.RepairLimit > 1) {
			return errors.New("missing model role for publication corrections: " + role)
		}
	}
	for name, id := range g.Checks {
		if !core.ValidFailures([]core.CheckFailure{{Name: name, App: id, Run: 1}}) {
			return errors.New("invalid required check name or App for corrections")
		}
	}
	for name, hint := range g.RepairHints {
		if g.Checks[name] <= 0 || !project.SafeText(hint, 240) || strings.TrimSpace(hint) == "" || strings.IndexFunc(hint, unicode.IsControl) >= 0 {
			return errors.New("repair hints require a configured check and up to 240 bytes of plain text")
		}
	}
	// Leave room for the objective, grants and a file excerpt at the smallest context allowance.
	if data, err := json.Marshal([]any{g.Checks, g.RepairHints}); err != nil || len(data) > 720 {
		return errors.New("check names and repair hints exceed the correction context allowance")
	}
	return nil
}
