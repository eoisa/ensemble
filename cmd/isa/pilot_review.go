package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"slices"
	"time"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/publication"
)

type pilotComparison struct {
	Outcomes        *outcomeComparison `json:"outcomes,omitempty"`
	SinglePilot     bool               `json:"singlePilot,omitempty"`
	Preview         string             `json:"previewId"`
	Scope           core.Scope         `json:"scope"`
	Mission         string             `json:"mission"`
	Revision        int                `json:"revision"`
	Plan            string             `json:"planSHA256"`
	Record          string             `json:"pilotSHA256"`
	Ledger          string             `json:"ledgerSHA256"`
	Statement       string             `json:"statementSHA256"`
	Checks          core.CheckScores   `json:"checks"`
	EachFileChecked bool               `json:"eachFileChecked,omitempty"`
	OwnerChecked    bool               `json:"ownerChecksPassed"`
	Base            string             `json:"baseCommit"`
	Head            string             `json:"head"`
	Commits         int                `json:"commits"`
	Pull            string             `json:"pull"`
	Comment         string             `json:"comment"`
	CheckedAt       time.Time          `json:"githubCheckedAt"`
	Accounts        int                `json:"modelAccounts"`
	Unresolved      int                `json:"unresolvedModelAliases"`
	Unpriced        int64              `json:"unpricedAttempts"`
	Maximum         int64              `json:"approvedMaxMicros"`
	Budget          int64              `json:"missionBudgetMicros"`
	Spent           int64              `json:"spentMicros"`
	Comparison      string             `json:"comparison"`
}

// This consumes trusted exports. It does not authenticate their author,
// infer an invoice or repeat any network check on the operator's behalf.
func (p *pilotInputs) review(ctx context.Context, cfg *config.Config, scope core.Scope, dir, mission, approval, digest string, out io.Writer, follow ...string) error {
	var saved pilotPlan
	var r core.PilotRecord
	var observed publication.PublicationAudit
	if !core.ValidID(mission) || len(approval) != 64 || len(digest) != 64 {
		return errors.New("provide a mission ID and both independently retained SHA-256 values")
	}
	if _, err := pilotFile(dir, "plan.json", &saved); err != nil {
		return err
	}
	if _, err := pilotFile(dir, "pilot.json", &r); err != nil {
		return err
	}
	g, u := r.GitHub, r.Usage
	if !r.Consistent() || r.Record != digest || g.Scope != scope || g.Mission != mission || !u.Eligible || !u.Comparable() {
		return errors.New("expected a matching delivered mission with distinct, settled model receipts")
	}
	plan, err := p.plan(ctx, cfg, scope, saved.Max, r.Created)
	if err != nil {
		return err
	}
	if plan.SinglePilot != r.SinglePilot || plan != saved || plan.Plan != approval || plan.Preview != r.Preview || plan.LaunchBudget != r.Budget || g.Revision != 1 || plan.Snapshot != g.Snapshot || plan.Base != g.Base.Commit ||
		plan.Files != g.Base.Files || plan.PrivateTests != r.OwnerChecked || plan.RequireEachFile != r.EachFileChecked || p.Split.Review != r.SourceReview || r.Budget > plan.Max ||
		r.Checks == nil || r.Checks.Total != plan.Total || r.Checks.Baseline != plan.Baseline {
		return errors.New("the approved plan, source checks or spending ceiling differ from the delivery")
	}
	paths := make([]string, len(p.Selection.Files))
	for i, f := range p.Selection.Files {
		paths[i] = f.Path
	}
	if !slices.Equal(paths, g.Paths) {
		return errors.New("the delivered file set differs from the original selection")
	}
	// The ledger covers every revision, including any interrupted work.
	w := cfg.Workspace(scope)
	for _, a := range u.Accounts {
		matched := false
		for _, route := range w.Routes {
			if a.Provider == route.Provider && a.Account == route.QuotaID() {
				matched = true
				break
			}
		}
		if !matched || a.First.Before(r.Created) || a.Last.After(r.Updated) {
			return errors.New("a charged account or reservation falls outside this pilot")
		}
	}
	if _, err := pilotFile(dir, "audit.json", &observed); err != nil {
		return err
	}
	// Empty confirmation builds the offline plan. Do not copy a digest
	// supplied by a file into either credentialed inspection path.
	expected, err := publication.AuditPublication(ctx, cfg, scope, g, "")
	expected.CheckedAt, expected.Mode, expected.TokenRevoked = observed.CheckedAt, "verified", true
	if err != nil || observed.CheckedAt == nil || observed.CheckedAt.Before(r.Updated) || observed.CheckedAt.After(time.Now()) ||
		!reflect.DeepEqual(expected, observed) {
		return errors.New("expected a verified post-delivery GitHub audit for this exact record")
	}
	statement, err := pilotFile(dir, "statement.json", nil)
	if err != nil {
		return err
	}
	bill := accountComparison{UsageReport: u}
	if err := bill.compare(statement); err != nil {
		return err
	}
	if bill.Status != "equal" {
		return errors.New("statement differs from the pilot ledger. Inspect isa usage with the statement")
	}
	var result *outcomeComparison
	if len(follow) > 0 {
		if len(follow) != 3 || follow[0] != "--outcomes" || p.Selection.Selection == nil {
			return errors.New("use --outcomes PORTFOLIO FOLLOWUP with a portfolio pilot")
		}
		result = &outcomeComparison{Plan: plan.Plan, Pilot: r.Record, ReviewedCommit: observed.Head}
		checks, err := result.observe(p.Selection.Selection, follow[1], follow[2], r.Created, r.Updated, time.Now())
		if err != nil {
			return err
		}
		if !p.Selection.Selection.MatchesBaseline(plan.Baseline, checks) || checks.Count != plan.Total {
			return errors.New("the selected portfolio checks differ from the approved pilot")
		}
	}
	return json.NewEncoder(out).Encode(pilotComparison{Outcomes: result, SinglePilot: r.SinglePilot, Preview: r.Preview, Scope: scope, Mission: mission, Revision: g.Revision,
		Plan: plan.Plan, Record: r.Record, Ledger: u.Ledger, Statement: bill.Statement, Checks: *r.Checks, OwnerChecked: r.OwnerChecked, EachFileChecked: r.EachFileChecked,
		Base: g.Base.Commit, Head: observed.Head, Commits: observed.Commits, Pull: g.Pull, Comment: g.Comment, CheckedAt: *observed.CheckedAt,
		Accounts: len(u.Accounts), Unresolved: plan.Unresolved, Unpriced: u.Unpriced, Maximum: plan.Max, Budget: r.Budget, Spent: u.Spent, Comparison: "matched"})
}
