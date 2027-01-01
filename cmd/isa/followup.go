package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"slices"
	"time"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/intake"
	"github.com/eoisa/isa-harness/internal/project"
	"github.com/eoisa/isa-harness/internal/strictjson"
	"github.com/eoisa/isa-harness/internal/workset"
)

type observationPeriod struct {
	From  time.Time `json:"from"`
	Until time.Time `json:"until"`
}

type outcomeObservation struct {
	Version   int               `json:"version"`
	Commit    string            `json:"reviewedCommit"`
	Before    observationPeriod `json:"before"`
	Effective time.Time         `json:"effectiveAt"`
	After     observationPeriod `json:"after"`
	Period    string            `json:"periodColumn,omitempty"`
	CSV       string            `json:"csv"`
}

type observedCount struct {
	Successes uint64 `json:"successes"`
	Trials    uint64 `json:"trials"`
	Percent   string `json:"percent"`
	Samples   int    `json:"samples"`
}

type observedChange struct {
	Group      string        `json:"group"`
	Selected   bool          `json:"selected"`
	Before     observedCount `json:"before"`
	After      observedCount `json:"after"`
	Difference string        `json:"percentagePointChange"`
	Direction  string        `json:"direction"`
}

type outcomeComparison struct {
	Version        int               `json:"version"`
	Basis          string            `json:"basis"`
	Receipt        string            `json:"receiptSHA256,omitempty"`
	Bundle         string            `json:"bundleSHA256,omitempty"`
	Plan           string            `json:"planSHA256,omitempty"`
	Pilot          string            `json:"pilotSHA256,omitempty"`
	Portfolio      string            `json:"portfolioSHA256"`
	Observation    string            `json:"followupSHA256"`
	ReviewedCommit string            `json:"reviewedCommit"`
	Metric         string            `json:"metric"`
	Selected       string            `json:"selected"`
	Before         observationPeriod `json:"before"`
	Effective      time.Time         `json:"effectiveAt"`
	After          observationPeriod `json:"after"`
	Period         string            `json:"periodColumn,omitempty"`
	Rows           []observedChange  `json:"groups"`
	Limit          string            `json:"interpretation"`
}

func (o outcomeObservation) validFor(commit string, baselineBy, earliest, now time.Time) bool {
	if o.Version != 1 || o.Commit != commit || o.Before.From.IsZero() || o.Before.Until.IsZero() || o.Effective.IsZero() ||
		o.After.From.IsZero() || o.After.Until.IsZero() || !o.Before.From.Before(o.Before.Until) ||
		o.Before.Until.After(o.Effective) || o.Effective.After(o.After.From) || !o.After.From.Before(o.After.Until) ||
		o.After.Until.After(now) {
		return false
	}
	return (baselineBy.IsZero() || !o.Before.Until.After(baselineBy)) &&
		(earliest.IsZero() || !o.Effective.Before(earliest))
}

func (r reviewReceipt) supportsFollowUp(bundle []byte) bool {
	if !r.Verified || r.Selection == nil || r.Selection.Checker != r.Checker || r.BundleSHA256 != core.Digest(bundle) || len(bundle) == 0 ||
		r.BaseHash == r.CandidateHash || r.Candidate == r.Verdict || r.Checks < 2 || !r.Bundle.MatchesReceipt(r.Mission, r.Revision) ||
		!hasID(r.Snapshot, "src") || !hasID(r.Candidate, "artifact") || !hasID(r.Verdict, "artifact") {
		return false
	}
	for _, d := range []string{r.Suite, r.Checker, r.SourceSHA256, r.PatchSHA256, r.ReviewHash, r.BaseHash, r.CandidateHash} {
		if !workset.Fingerprint(d) {
			return false
		}
	}
	if h := r.Holdout; h != nil {
		if !workset.Fingerprint(h.SHA256) || h.Passed == nil || !*h.Passed || h.Total <= 0 {
			return false
		}
		checked := 0
		for _, g := range h.Groups {
			if g.Name == "" || g.Baseline < 0 || g.Baseline > g.Total || g.Total <= 0 || g.Total > h.Total-checked || g.Candidate == nil || *g.Candidate != g.Total {
				return false
			}
			checked += g.Total
		}
		if checked != h.Total {
			return false
		}
	}
	if f := r.Fleet; f != nil {
		d := f.Delivery
		if !hasID(f.Mission, "mission") || f.Mission == r.Mission || d.Mission != r.Mission || d.Revision != r.Revision ||
			d.Candidate != r.Candidate || d.Verdict != r.Verdict || d.Patch != r.PatchSHA256 ||
			!workset.Fingerprint(d.Pin) || !workset.Fingerprint(d.Template) || !workset.Fingerprint(f.Profile.Digest) ||
			!f.Passed || f.Profile.Checker != r.Checker || f.Profile.Cases <= 0 || f.Replayed < 1 || f.Replayed != f.Profile.Jobs || f.Grades.Jobs != f.Replayed ||
			f.Grades.Passing != f.Replayed || f.Grades.Cases != f.Profile.Cases || f.Grades.Passed != f.Grades.Cases {
			return false
		}
	}
	return true
}

// Subtract exact rates before rounding. Each displayed percentage may
// already have lost the change, and cross-products may exceed uint64.
func changeSinceReview(a, b project.Rate, selected string) observedChange {
	rate := func(r project.Rate) *big.Rat {
		return new(big.Rat).SetFrac(new(big.Int).SetUint64(r.Successes), new(big.Int).SetUint64(r.Trials))
	}
	counts := func(r project.Rate) observedCount { return observedCount{r.Successes, r.Trials, r.Percent, r.Samples} }
	points := new(big.Rat).Sub(rate(b), rate(a))
	points.Mul(points, big.NewRat(100, 1))
	direction := [...]string{"lower", "unchanged", "higher"}[points.Sign()+1]
	value := points.FloatString(4)
	if value == "-0.0000" {
		value = "0.0000"
	}
	return observedChange{a.Group, a.Group == selected, counts(a), counts(b), value, direction}
}

func compareFollowUp(args []string, w io.Writer, now time.Time) error {
	if len(args) != 6 || args[0] != "--receipt-sha256" || !workset.Fingerprint(args[1]) {
		return errors.New("use isa outcomes compare --receipt-sha256 DIGEST RECEIPT BUNDLE PORTFOLIO FOLLOWUP")
	}
	invalid := errors.New("use a verified portfolio receipt, its original digest and the unchanged review bundle")
	receipt, err := boundedFile(args[2], 4<<20)
	var r reviewReceipt
	if err != nil || core.Digest(receipt) != args[1] || strictjson.Decode(bytes.NewReader(receipt), &r, 4<<20) != nil {
		return invalid
	}
	bundle, err := boundedFile(args[3], 20<<20)
	if err != nil || !r.supportsFollowUp(bundle) {
		return invalid
	}
	report := outcomeComparison{Receipt: args[1], Bundle: r.BundleSHA256, ReviewedCommit: r.Commit}
	// Review receipts created before deterministic exports have no verdict time.
	var verdict time.Time
	if r.VerdictUnix > 0 {
		verdict = time.Unix(r.VerdictUnix, 0)
	}
	checks, err := report.observe(r.Selection, args[4], args[5], verdict, verdict, now)
	if err != nil {
		return err
	}
	if checks.Count != r.Checks || checks.Digest != r.Suite {
		return invalid
	}
	return json.NewEncoder(w).Encode(report)
}

// observe joins the original survey to an owner-reported observation.
// The caller supplies the approved local receipt or reviewed GitHub head.
func (report *outcomeComparison) observe(s *intake.Selection, portfolio, observation string, baselineBy, earliest, now time.Time) (project.CheckInfo, error) {
	var empty project.CheckInfo
	plan, err := boundedFile(portfolio, 4<<20)
	if err != nil || s == nil || core.Digest(plan) != s.Input {
		return empty, errors.New("use the original portfolio file from the receipt")
	}
	raw, err := boundedFile(observation, 1<<20)
	var o outcomeObservation
	if err != nil || strictjson.Decode(bytes.NewReader(raw), &o, 1<<20) != nil || !o.validFor(report.ReviewedCommit, baselineBy, earliest, now) {
		return empty, errors.New("use the reviewed commit and completed nonoverlapping periods before and after the reported change")
	}
	after, checks, err := s.CompareSurvey(plan, o.CSV, o.Period)
	if err != nil {
		return empty, err
	}
	report.Version = 1
	report.Basis = "owner_reported_observation"
	report.Portfolio, report.Observation = s.Input, core.Digest(raw)
	report.Metric, report.Selected = s.Outcome.Name, s.Selected
	report.Before, report.After, report.Effective, report.Period = o.Before, o.After, o.Effective, o.Period
	report.Limit = "The owner supplied the dates and counts. This comparison cannot verify deployment, distinct visitors or what caused a change."
	for _, a := range s.Outcome.Rates {
		i := slices.IndexFunc(after.Rates, func(v project.Rate) bool { return v.Group == a.Group })
		if i < 0 {
			return empty, errors.New("a follow-up group is missing")
		}
		row := changeSinceReview(a, after.Rates[i], s.Selected)
		if row.Selected {
			report.Rows = append([]observedChange{row}, report.Rows...)
		} else {
			report.Rows = append(report.Rows, row)
		}
	}
	return checks, nil
}
