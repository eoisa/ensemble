package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"reflect"
	"slices"
	"time"

	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/intake"
)

var (
	errTrialPair  = errors.New("need two complete trials of the same requests, inputs, scope and checks")
	errTrialReuse = errors.New("the runs share a mission. A recovered result is not a new trial")
)

// These durations come from the mission record on the pinned report.
// They exclude no-change controls, local export and detached verification.
// The trial reader limits suites to 32 cases, each created with time.Sub.
const maxMissionMillis = int64(math.MaxInt64 / int64(time.Millisecond))

type trialDurations struct {
	Missions      int      `json:"missions"`
	Sum           int64    `json:"sumMillis"`
	Accepted      int64    `json:"acceptedMillis"`
	Stopped       int64    `json:"stoppedMillis"`
	Withheld      int64    `json:"withheldMillis"`
	Median        *float64 `json:"medianMillis"`
	P95           *int64   `json:"p95Millis"`
	PerAcceptance *float64 `json:"millisPerAcceptance"`
}

func missionDurations(rows []trialResult) trialDurations {
	var d trialDurations
	var samples []int64
	accepted := 0
	for _, r := range rows {
		switch r.Status {
		case "accepted":
			d.Accepted += r.Millis
			accepted++
		case "stopped":
			d.Stopped += r.Millis
		case "withheld":
			d.Withheld += r.Millis
		default:
			continue
		}
		samples = append(samples, r.Millis)
	}
	d.Sum = d.Accepted + d.Stopped + d.Withheld
	d.Missions = len(samples)
	if n := len(samples); n > 0 {
		slices.Sort(samples)
		v := float64(samples[(n-1)/2]+samples[n/2]) / 2
		d.Median = &v
		if n >= 20 {
			// Nearest rank. Below 20 even one observation is over 5%.
			p := samples[(95*n+99)/100-1]
			d.P95 = &p
		}
	}
	if accepted > 0 {
		// Retain the time spent on all unsuccessful attempts.
		v := float64(d.Sum) / float64(accepted)
		d.PerAcceptance = &v
	}
	return d
}

type comparedRun struct {
	Time        trialDurations `json:"recordedTime"`
	Report      string         `json:"reportSHA256"`
	Accepted    int            `json:"accepted"`
	Stopped     int            `json:"stopped"`
	Withheld    int            `json:"withheld"`
	Replayed    int            `json:"replayed"`
	Protected   int            `json:"protectedExamples"`
	Private     int            `json:"privateExamples"`
	Turns       int            `json:"modelTurns"`
	PerDelivery *float64       `json:"turnsPerAcceptance"`
}

type comparedCase struct {
	ID           string `json:"id"`
	Before       string `json:"before"`
	After        string `json:"after"`
	Change       string `json:"change"`
	BeforeTurns  int    `json:"beforeTurns"`
	AfterTurns   int    `json:"afterTurns"`
	BeforeMillis int64  `json:"beforeMillis"`
	AfterMillis  int64  `json:"afterMillis"`
	SamePatch    *bool  `json:"samePatch,omitempty"`
}

type trialComparison struct {
	Before     comparedRun    `json:"before"`
	After      comparedRun    `json:"after"`
	Retained   int            `json:"retained"`
	Gained     int            `json:"gained"`
	Lost       int            `json:"lost"`
	Unresolved int            `json:"unresolved"`
	NoChange   int            `json:"noChange"`
	Cases      []comparedCase `json:"cases"`
}

func trialCompare(ctx context.Context, args []string, out io.Writer) error {
	usage := errors.New("use ensemble trial-compare --repo DIR --suite FILE.json [--after-suite FILE.json] --before DIR --before-sha256 DIGEST --after DIR --after-sha256 DIGEST")
	var repo, suite, afterSuite, beforeDir, afterDir, first, second string
	flags := map[string]*string{"--repo": &repo, "--suite": &suite, "--after-suite": &afterSuite, "--before": &beforeDir, "--after": &afterDir, "--before-sha256": &first, "--after-sha256": &second}
	for len(args) > 0 {
		v := flags[args[0]]
		if len(args) < 2 || v == nil || *v != "" || args[1] == "" {
			return usage
		}
		*v, args = args[1], args[2:]
	}
	if repo == "" || suite == "" || beforeDir == "" || afterDir == "" || len(first) != 64 || len(second) != 64 {
		return usage
	}
	if afterSuite == "" {
		afterSuite = suite
	}
	a, err := readSavedTrial(suite, beforeDir, first)
	if err != nil {
		return fmt.Errorf("before: %w", err)
	}
	b, err := readSavedTrial(afterSuite, afterDir, second)
	if err != nil {
		return fmt.Errorf("after: %w", err)
	}
	if err := matchTrials(a, b); err != nil {
		return err
	}
	checker, err := openTrialChecker(ctx, len(a.plan.Cases)*2)
	if err != nil {
		return err
	}
	defer checker.close()
	report := compareResults(a, b)
	if err := recheckResults(ctx, repo, a, &report.Before, checker); err != nil {
		return fmt.Errorf("before: %w", err)
	}
	if err := recheckResults(ctx, repo, b, &report.After, checker); err != nil {
		return fmt.Errorf("after: %w", err)
	}
	return json.NewEncoder(out).Encode(report)
}

// Compare approvals after checking each seal. A new study key requests a
// new run. A disposable service can listen on a different local port.
// Identity, behavior, supplied data, budgets and discussion must agree.
func matchTrials(a, b savedTrial) error {
	if !reflect.DeepEqual(a.suite.Cases, b.suite.Cases) || a.plan.Requests < 1 ||
		a.plan.Requests != b.plan.Requests || !a.report.Complete || !b.report.Complete ||
		a.plan.Limit != a.plan.Requests*core.DeviceCalls || b.plan.Limit != a.plan.Limit {
		return errTrialPair
	}
	seen := map[string]bool{}
	var account [5]string
	for i, test := range a.suite.Cases {
		var before trialJob
		for k, trial := range []savedTrial{a, b} {
			row, job := trial.report.Cases[i], trial.plan.Cases[i]
			if row.ID != test.ID || job.ID != row.ID || row.Millis < 0 || row.Millis > maxMissionMillis || row.Turns < 0 || row.Turns > core.DeviceCalls {
				return errTrialPair
			}
			if job.NoChange != nil {
				if job.Solve != nil || job.Owner != nil || !reflect.DeepEqual(row, trialResult{ID: test.ID, Status: "no_change"}) {
					return errTrialPair
				}
			} else {
				if job.Solve == nil || job.Owner == nil || !hasID(row.Mission, "mission") {
					return errTrialPair
				}
				if seen[row.Mission] {
					return errTrialReuse
				}
				seen[row.Mission] = true
				p := *job.Solve
				key := [5]string{p.Tenant, p.Workspace, p.Actor, p.Checker, p.Profile}
				if len(seen) == 1 {
					account = key
				}
				if key != account || p.Version != 1 || p.Origin == "" || p.Goal != test.Goal || p.TeamOnly != test.TeamOnly ||
					p.Source.Base != test.Commit || p.Fleet != nil || p.Holdout != nil || !core.RecordedDeviceModel(p.Profile) ||
					p.CallLimit != core.DeviceCalls || p.RunID != "trial-"+core.Digest([]byte(trial.suite.Study+"\n"+test.ID)) {
					return errTrialPair
				}
				seal := p.Approval
				p.Approval = ""
				body, err := json.Marshal(p)
				if err != nil || seal != core.Digest(body) {
					return errTrialPair
				}
				p.Origin, p.RunID = "", ""
				job.Solve = &p
			}
			if k == 0 {
				before = job
			} else if !reflect.DeepEqual(before, job) {
				return errTrialPair
			}
		}
	}
	if len(seen) != 2*a.plan.Requests {
		return errTrialPair
	}
	return nil
}

// Re-grade actual deliveries. For a held change there is deliberately
// no patch to re-run. Reconstruct the approved baseline and verify the
// withheld receipt, keeping it outside the acceptance count.
func recheckResults(ctx context.Context, repo string, trial savedTrial, totals *comparedRun, b *batchChecker) error {
	for i, test := range trial.suite.Cases {
		if err := ctx.Err(); err != nil {
			return err
		}
		row, job := trial.report.Cases[i], trial.plan.Cases[i]
		bad := fmt.Errorf("case %d: %w", i+1, errTrialReplay)
		if row.Status == "accepted" {
			n, err := replayTrialCase(ctx, repo, trial.input, trial.dir, i, test, job, row, b, nil)
			if err != nil {
				return bad
			}
			totals.Replayed++
			totals.Protected += n
			totals.Private += row.Examples
			continue
		}
		file := filepath.Join(trial.input, test.Plan+test.Portfolio)
		raw, err := snapshotInput(file)
		if err != nil {
			return bad
		}
		var src intake.Receipt
		var data []byte
		if test.Plan != "" {
			src, data, err = intake.Prepare(ctx, repo, test.Commit, raw)
		} else {
			src, data, err = survey(ctx, repo, test.Commit, raw, "", b)
		}
		if err != nil {
			return bad
		}
		if row.Status == "no_change" {
			if src.Action != "no_change" || !reflect.DeepEqual(&src, job.NoChange) {
				return bad
			}
			continue
		}
		if job.Solve == nil || job.Owner == nil || !reflect.DeepEqual(src, job.Solve.Source) || src.SHA256 != core.Digest(data) ||
			test.Holdout == "" || row.Patch != "" || row.Bundle != "" {
			return bad
		}
		h, err := holdoutForInput(ctx, filepath.Join(trial.input, test.Holdout), data, job.Solve.Checker, b)
		if err != nil || !reflect.DeepEqual(h.report, *job.Owner) {
			return bad
		}
		switch row.Status {
		case "stopped":
			if (row.State != "blocked" && row.State != "failed") || row.Receipt != "" || row.Examples != 0 || row.Baseline != 0 || row.Candidate != nil {
				return bad
			}
		case "withheld":
			if !matchesWithheld(trial.dir, i, row, *job.Owner) {
				return bad
			}
		default:
			return bad
		}
	}
	if totals.Replayed != totals.Accepted {
		return errTrialReplay
	}
	return nil
}

func matchesWithheld(dir string, i int, row trialResult, want holdoutReport) bool {
	var receipt struct {
		Action  string        `json:"action"`
		Mission string        `json:"mission"`
		Patch   string        `json:"patchSHA256"`
		Holdout holdoutReport `json:"holdout"`
	}
	if row.State != "delivered" || row.Candidate == nil || trialEvidence(dir, fmt.Sprintf("case-%02d.json", i+1), row.Receipt, &receipt) != nil ||
		receipt.Action != "withheld" || receipt.Mission != row.Mission || len(receipt.Patch) != 64 {
		return false
	}
	if _, err := hex.DecodeString(receipt.Patch); err != nil {
		return false
	}
	got := receipt.Holdout
	if got.Passed == nil || *got.Passed || got.Total != row.Examples {
		return false
	}
	got.Passed = nil
	var old, newTotal int
	for i, g := range got.Groups {
		if g.Candidate == nil || *g.Candidate < 0 || *g.Candidate > g.Total {
			return false
		}
		old += g.Baseline
		newTotal += *g.Candidate
		got.Groups[i].Candidate = nil
	}
	return newTotal < got.Total && old == row.Baseline && newTotal == *row.Candidate && reflect.DeepEqual(got, want)
}

func compareResults(a, b savedTrial) trialComparison {
	summary := func(t savedTrial) comparedRun {
		r := t.report
		s := comparedRun{Time: missionDurations(r.Cases), Report: t.digest, Accepted: r.Accepted, Stopped: r.Stopped, Withheld: r.Withheld, Turns: r.Turns}
		if r.Accepted > 0 {
			v := float64(r.Turns) / float64(r.Accepted)
			s.PerDelivery = &v
		}
		return s
	}
	d := trialComparison{Before: summary(a), After: summary(b)}
	for i, x := range a.report.Cases {
		y := b.report.Cases[i]
		c := comparedCase{ID: x.ID, Before: x.Status, After: y.Status, BeforeTurns: x.Turns, AfterTurns: y.Turns, BeforeMillis: x.Millis, AfterMillis: y.Millis}
		switch {
		case x.Status == "no_change":
			d.NoChange++
			c.Change = "no_change"
		case x.Status == "accepted" && y.Status == "accepted":
			d.Retained++
			same := x.Patch == y.Patch
			c.Change, c.SamePatch = "retained", &same
		case x.Status == "accepted":
			d.Lost++
			c.Change = "lost"
		case y.Status == "accepted":
			d.Gained++
			c.Change = "gained"
		default:
			d.Unresolved++
			c.Change = "unresolved"
		}
		d.Cases = append(d.Cases, c)
	}
	return d
}
