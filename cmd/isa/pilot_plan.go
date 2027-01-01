package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/intake"
	"github.com/eoisa/isa-harness/internal/providers"
	"github.com/eoisa/isa-harness/internal/publication"
	"github.com/eoisa/isa-harness/internal/strictjson"
)

type pilotInputs struct {
	Launch      core.PilotLaunch
	Selection   intake.Receipt
	Split       splitReceipt
	Models      providers.ModelReview
	Destination publication.DestinationReview
}

type pilotPlan struct {
	SinglePilot     bool       `json:"singlePilot,omitempty"`
	Preview         string     `json:"previewId"`
	LaunchBudget    int64      `json:"launchBudgetMicros"`
	Scope           core.Scope `json:"scope"`
	Snapshot        string     `json:"snapshot"`
	Repository      string     `json:"repository"`
	Issue           int        `json:"issue"`
	Base            string     `json:"baseCommit"`
	Files           string     `json:"filesDigest"`
	RequireEachFile bool       `json:"requireEachFile,omitempty"`
	PrivateTests    bool       `json:"ownerChecksRequired"`
	Baseline        int        `json:"baseline"`
	Total           int        `json:"total"`
	Unresolved      int        `json:"unresolvedModelAliases"`
	Max             int64      `json:"maxMicros"`
	Plan            string     `json:"planSHA256"`
}

// Names are fixed by the command. No fields in any receipt are filenames.
func pilotFile(dir, name string, value any) ([]byte, error) {
	file := filepath.Join(dir, name)
	bad := fmt.Errorf("expected a regular, bounded %s from the pilot", name)
	if info, err := os.Lstat(file); err != nil || !info.Mode().IsRegular() {
		return nil, bad
	}
	raw, err := boundedFile(file, 4<<20)
	if err != nil || value != nil && strictjson.Decode(bytes.NewReader(raw), value, 4<<20) != nil {
		return nil, bad
	}
	return raw, nil
}

func (p *pilotInputs) load(dir string) error {
	for _, f := range []struct {
		name  string
		value any
	}{
		{"launch.json", &p.Launch}, {"selection.json", &p.Selection}, {"receipt.json", &p.Split},
		{"models.json", &p.Models}, {"destination.json", &p.Destination},
	} {
		if _, err := pilotFile(dir, f.name, f.value); err != nil {
			return err
		}
	}
	return nil
}

func (p *pilotInputs) plan(ctx context.Context, cfg *config.Config, scope core.Scope, max int64, at time.Time) (pilotPlan, error) {
	var zero pilotPlan
	w := cfg.Workspace(scope)
	if w == nil || cfg.Demo || w.Sandbox == nil || w.Sandbox.Function == nil || w.GitHub == nil || w.Sandbox.Snapshot != w.GitHub.Snapshot ||
		max <= 0 || max > w.Policy.Budget {
		return zero, errors.New("expected a connected workspace with detached checks, a GitHub target and a positive ceiling within its budget")
	}
	c, s, f := p.Selection, p.Split, w.Sandbox.Function
	l := p.Launch
	if len(l.Preview) != 64 || strings.Trim(l.Preview, "0123456789abcdef") != "" || l.At.IsZero() || l.At.After(at) ||
		l.SinglePilot != w.Policy.SinglePilot || l.Scope != scope || l.Snapshot != w.Sandbox.Snapshot || l.Binding != w.Binding() || l.SourceReview != s.Review ||
		l.OwnerChecks != (f.Holdout != nil) || l.RequireEachFile != (f.Holdout != nil && f.Holdout.RequireEachFile) || l.Budget < 1 || l.Budget > max {
		return zero, errors.New("expected a checked publication draft in this workspace with matching source, owner checks and budget")
	}
	if s.ObjectInput != c.ObjectInput || s.Input != c.SHA256 || s.Private != f.SHA256 || s.Review != f.Review || s.Checker != w.Sandbox.Digest ||
		s.PairStatements != f.PairStatements || len(s.Source) != 64 || strings.Trim(s.Source, "0123456789abcdef") != "" ||
		c.Checks != s.Total || !(core.CheckScores{Baseline: s.Passed, Candidate: s.Total, Total: s.Total}).Valid(true) {
		return zero, errors.New("the selected source, private checker and recorded baseline must match the configured review")
	}
	if c.Selection != nil && !pilotSelection(c, s) {
		return zero, errors.New("the selected portfolio area differs from the private baseline")
	}
	if err := providers.CheckModelEvidence(ctx, cfg, scope, p.Models, at); err != nil {
		return zero, err
	}
	// The empty approval is intentional. Both comparisons are strictly offline.
	d, err := publication.ReviewDestination(ctx, cfg, scope, c, "")
	d.Mode, d.TokenRevoked, d.CheckedAt = "verified", true, p.Destination.CheckedAt
	if err != nil || d.CheckedAt == nil || d.CheckedAt.IsZero() || d.CheckedAt.After(at) || !reflect.DeepEqual(d, p.Destination) {
		return zero, errors.New("expected prior verified GitHub destination evidence for this exact selection")
	}
	raw, err := json.Marshal([]any{"isa-pilot-plan-v1", w.Binding(), max, p})
	if err != nil {
		return zero, err
	}
	r := pilotPlan{SinglePilot: l.SinglePilot, Scope: scope, Preview: l.Preview, LaunchBudget: l.Budget, Snapshot: d.Snapshot, Repository: d.Repository, Issue: d.Issue, Base: d.Commit,
		Files: d.FilesDigest, PrivateTests: f.Holdout != nil, RequireEachFile: l.RequireEachFile, Baseline: s.Passed, Total: s.Total, Max: max, Plan: core.Digest(raw)}
	for _, check := range p.Models.Checks {
		if check.Metadata.ReceiptUnresolved {
			r.Unresolved++
		}
	}
	return r, nil
}

func pilotSelection(c intake.Receipt, s splitReceipt) bool {
	a := c.Selection
	if a.Checker != s.Checker || a.Selected == "" {
		return false
	}
	n := 0
	for _, area := range a.Areas {
		if area.Group == a.Selected || area.Decision == "selected" {
			if area.Group != a.Selected || area.Decision != "selected" || area.Passed != s.Passed || area.Checks.ObjectInput != s.ObjectInput || area.Checks.Count != s.Total ||
				area.Missing == 0 || area.Missing > area.Trials || !reflect.DeepEqual(area.Files, c.Files) {
				return false
			}
			n++
		}
	}
	return n == 1
}

func pilotCommand(ctx context.Context, path string, args []string, out io.Writer) error {
	planning := len(args) == 4 && args[0] == "pilot-plan"
	reviewing := (len(args) == 6 || (len(args) == 9 && args[6] == "--outcomes")) && args[0] == "pilot-review"
	if !planning && !reviewing {
		return errors.New("use isa pilot-plan TENANT/SPACE DIR MAX_MICROS or isa pilot-review TENANT/SPACE DIR MISSION PLAN_SHA256 PILOT_SHA256 [--outcomes PORTFOLIO FOLLOWUP]")
	}
	tenant, space, found := strings.Cut(args[1], "/")
	scope := core.Scope{Tenant: tenant, Space: space}
	if !found || !scope.Valid() || args[2] == "" {
		return errors.New("expected TENANT/SPACE and a private evidence directory")
	}
	cfg, err := config.Read(path)
	if err != nil {
		return errors.New("could not load a connected configuration for review")
	}
	dir := args[2]
	var p pilotInputs
	if err := p.load(dir); err != nil {
		return err
	}
	if reviewing {
		return p.review(ctx, cfg, scope, dir, args[3], args[4], args[5], out, args[6:]...)
	}
	max, err := strconv.ParseInt(args[3], 10, 64)
	if err != nil || strconv.FormatInt(max, 10) != args[3] {
		return errors.New("expected the maximum mission budget in whole USD microdollars")
	}
	plan, err := p.plan(ctx, cfg, scope, max, time.Now().UTC())
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(plan)
}
