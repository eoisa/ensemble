package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"

	"github.com/eoisa/isa-harness/internal/core"
)

type trialResult struct {
	ID        string `json:"id"`
	Status    string `json:"status"`
	Mission   string `json:"mission,omitempty"`
	State     string `json:"missionState,omitempty"`
	Reason    string `json:"stopCategory,omitempty"`
	Turns     int    `json:"modelTurns"`
	Millis    int64  `json:"missionMillis"`
	Examples  int    `json:"privateExamples,omitempty"`
	Baseline  int    `json:"before,omitempty"`
	Candidate *int   `json:"after,omitempty"`
	Patch     string `json:"patchSHA256,omitempty"`
	Receipt   string `json:"receiptSHA256,omitempty"`
	Bundle    string `json:"bundleSHA256,omitempty"`
}

type trialReport struct {
	Approval    string        `json:"approval"`
	Complete    bool          `json:"complete"`
	AllAccepted bool          `json:"allAccepted"`
	Cases       []trialResult `json:"cases"`
	Planned     int           `json:"plannedMissions"`
	NoChange    int           `json:"noChange"`
	Accepted    int           `json:"accepted"`
	Withheld    int           `json:"withheld"`
	Stopped     int           `json:"stopped"`
	Unassessed  int           `json:"unassessed"`
	Turns       int           `json:"modelTurns"`
}

func (r *trialReport) totals() {
	r.Unassessed = r.Planned
	for _, row := range r.Cases {
		r.Turns += row.Turns
		switch row.Status {
		case "no_change":
			r.NoChange++
		case "accepted":
			r.Accepted++
			r.Unassessed--
		case "withheld":
			r.Withheld++
			r.Unassessed--
		case "stopped":
			r.Stopped++
			r.Unassessed--
		}
	}
	r.Complete = r.Unassessed == 0
	r.AllAccepted = r.Complete && r.Accepted > 0 && r.Accepted == r.Planned
}

func (c apiClient) runTrial(ctx context.Context, o trialOptions, p trialPlan, out, diagnostics io.Writer) error {
	report := trialReport{Approval: p.Approval, Planned: p.Requests}
	for _, job := range p.Cases {
		row := trialResult{ID: job.ID, Status: "pending"}
		if job.NoChange != nil {
			row.Status = "no_change"
		}
		report.Cases = append(report.Cases, row)
	}
	seen := map[string]bool{}
	var stop error
	for i, job := range p.Cases {
		if job.NoChange != nil {
			continue
		}
		row := &report.Cases[i]
		row.Status = "unconfirmed"
		fmt.Fprintf(diagnostics, "Case %d of %d\n", i+1, len(p.Cases))
		stem := fmt.Sprintf("case-%02d", i+1)
		if err := c.runTrialJob(ctx, o, job, row, seen, stem, diagnostics); err != nil {
			stop = err
			break
		}
		fmt.Fprintln(diagnostics, "Result", row.Status)
	}
	report.totals()
	result, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	result = append(result, '\n')
	if err = writeSubmission(filepath.Join(o.out, "report.json"), result); err != nil {
		return err
	}
	fmt.Fprintln(diagnostics, "Report SHA-256", core.Digest(result))
	if _, err = out.Write(result); err != nil {
		return err
	}
	if stop != nil {
		return stop
	}
	if !report.AllAccepted {
		return errors.New("the trial needs review. See all cases in report.json")
	}
	return nil
}

// A stopped case is never resumed, steered or approved here. A pause or
// cancellation halts the schedule too. Transport and verification errors
// leave an unconfirmed case, with every later planned case still visible.
func (c apiClient) runTrialJob(ctx context.Context, o trialOptions, job trialJob, row *trialResult, seen map[string]bool, stem string, diagnostics io.Writer) error {
	p := *job.Solve
	if err := ctx.Err(); err != nil {
		return err
	}
	fresh, err := c.previewSolve(ctx, p.Source, p.Goal, p.RunID, p.TeamOnly)
	if err != nil || fresh.Approval != p.Approval {
		return errors.New("the local session or profile changed. Review the trial before continuing")
	}
	id, source, err := c.startSolve(ctx, p, job.data)
	if err != nil {
		return errors.New("submission unconfirmed. Recover with the same approval in a new directory")
	}
	if seen[id] {
		return errors.New("the same mission appeared twice")
	}
	seen[id] = true
	row.Mission = id
	fmt.Fprintln(diagnostics, "Follow the mission at", c.origin+"/#mission/"+id)
	m, err := c.awaitSolve(ctx, p, id, source)
	if err != nil || m.DeviceTurns < 0 || m.DeviceTurns > p.CallLimit || m.Spent != 0 || m.Held != 0 || m.Updated.Before(m.Created) {
		return errors.New("the local mission could not be confirmed. Inspect it in the console")
	}
	row.Turns = m.DeviceTurns
	row.Millis = m.Updated.Sub(m.Created).Milliseconds()
	if m.Blocker != nil && core.ValidID(m.Blocker.Category) {
		row.Reason = m.Blocker.Category
	}
	switch m.State {
	case "blocked", "failed":
		row.State = m.State
		row.Status = "stopped"
		return nil
	case "paused", "cancelled", "archived":
		row.State = m.State
		return errors.New("a mission was paused or stopped. No further cases submitted")
	case "delivered":
		row.State = m.State
	default:
		return errors.New("unexpected mission state. Inspect the console")
	}
	var raw bytes.Buffer
	var acceptedPatch string
	expected := &reviewSelection{acceptedPatch: &acceptedPatch, source: source, checker: p.Checker, revision: 1, selection: p.Source.Selection, scope: p}
	err = c.reviewInput(ctx, o.repo, filepath.Join(o.out, stem+".bundle"), id, job.data, expected, job.checks, &raw)
	var grade *holdoutReport
	withheld := errors.Is(err, errHoldout)
	switch {
	case withheld:
		var receipt struct {
			Action  string         `json:"action"`
			Mission string         `json:"mission"`
			Holdout *holdoutReport `json:"holdout"`
		}
		if json.Unmarshal(raw.Bytes(), &receipt) != nil || receipt.Action != "withheld" || receipt.Mission != id {
			return noReview
		}
		grade = receipt.Holdout
	case err != nil:
		return noReview
	default:
		var receipt reviewReceipt
		if json.Unmarshal(raw.Bytes(), &receipt) != nil || receipt.Mission != id || !receipt.Verified || receipt.BundleSHA256 == "" || receipt.SourceSHA256 != p.Source.SHA256 {
			return noReview
		}
		if acceptedPatch == "" || core.Digest([]byte(acceptedPatch)) != receipt.PatchSHA256 {
			return noReview
		}
		if err = writeSubmission(filepath.Join(o.out, stem+".patch"), []byte(acceptedPatch)); err != nil {
			return err
		}
		row.Patch = receipt.PatchSHA256
		row.Bundle = receipt.BundleSHA256
		grade = receipt.Holdout
	}
	if grade == nil || grade.SHA256 != job.Owner.SHA256 || grade.Passed == nil || *grade.Passed == withheld || grade.Total < 1 {
		return noReview
	}
	n := 0
	for _, g := range grade.Groups {
		if g.Candidate == nil {
			return noReview
		}
		n += *g.Candidate
		row.Baseline += g.Baseline
	}
	row.Examples = grade.Total
	row.Candidate = &n
	if err = writeSubmission(filepath.Join(o.out, stem+".json"), raw.Bytes()); err != nil {
		return err
	}
	row.Receipt = core.Digest(raw.Bytes())
	row.Status = "accepted"
	if withheld {
		row.Status = "withheld"
	}
	return nil
}
