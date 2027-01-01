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

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/intake"
	"github.com/eoisa/isa-harness/internal/project"
	"github.com/eoisa/isa-harness/internal/strictjson"
)

var errTrialReplay = errors.New("the local evidence does not match the retained trial")

// Replay starts with a separately retained digest of the complete result.
// It never connects to a service, opens a supplied Git pack or consumes any
// path from a receipt. It cannot certify withdrawn or unconfirmed work.
func trialReplay(ctx context.Context, args []string, out io.Writer) error {
	usage := errors.New("use isa trial-replay [--check-files] --repo DIR --suite FILE.json --results DIR --report-sha256 DIGEST")
	var dir, repo, suiteFile, digest string
	var checkFiles bool
	flags := map[string]*string{"--repo": &repo, "--suite": &suiteFile, "--results": &dir, "--report-sha256": &digest}
	for len(args) > 0 {
		if args[0] == "--check-files" && !checkFiles {
			checkFiles = true
			args = args[1:]
			continue
		}
		to := flags[args[0]]
		if len(args) < 2 || to == nil || *to != "" || args[1] == "" {
			return usage
		}
		*to = args[1]
		args = args[2:]
	}
	if dir == "" || repo == "" || suiteFile == "" || len(digest) != 64 {
		return usage
	}
	validated, err := readSavedTrial(suiteFile, dir, digest)
	if err != nil || validated.report.Accepted < 1 {
		return errTrialReplay
	}
	suite, p, r := validated.suite, validated.plan, validated.report
	type replay struct {
		Report      string           `json:"reportSHA256"`
		Planned     int              `json:"plannedMissions"`
		Accepted    int              `json:"accepted"`
		Replayed    int              `json:"replayed"`
		Protected   int              `json:"protectedExamples"`
		Private     int              `json:"privateExamples"`
		Withheld    int              `json:"withheld"`
		Stopped     int              `json:"stopped"`
		Unassessed  int              `json:"unassessed"`
		AllAccepted bool             `json:"allAccepted"`
		FileChecks  []omissionReview `json:"fileChecks,omitempty"`
	}
	result := replay{Report: digest, Planned: r.Planned, Accepted: r.Accepted, Withheld: r.Withheld, Stopped: r.Stopped, Unassessed: r.Unassessed, AllAccepted: r.AllAccepted}
	var reviews *[]omissionReview
	if checkFiles {
		reviews = &result.FileChecks
	}
	b, err := openTrialChecker(ctx, r.Accepted)
	if err != nil {
		return err
	}
	defer b.close()
	seen := map[string]bool{}
	for i, test := range suite.Cases {
		row, job := r.Cases[i], p.Cases[i]
		if row.ID != test.ID || job.ID != row.ID || (job.NoChange != nil) != (row.Status == "no_change") || (job.Solve == nil) != (job.NoChange != nil) || row.Mission != "" && seen[row.Mission] {
			return errTrialReplay
		}
		seen[row.Mission] = true
		if row.Status != "accepted" {
			continue
		}
		checks, err := replayTrialCase(ctx, repo, filepath.Dir(suiteFile), dir, i, test, job, row, b, reviews)
		if errors.Is(err, errFileChecks) {
			return fmt.Errorf("case %d: %w", i+1, errFileChecks)
		}
		if err != nil {
			return fmt.Errorf("case %d: %w", i+1, errTrialReplay)
		}
		result.Replayed++
		result.Protected += checks
		result.Private += row.Examples
	}
	return json.NewEncoder(out).Encode(result)
}

type savedTrial struct {
	suite              trialSuite
	plan               trialPlan
	report             trialReport
	input, dir, digest string
}

// Both offline commands authenticate the exact retained result and original
// plan before any referenced artifact is opened. Only a comparison can have
// zero accepted deliveries on one side.
func readSavedTrial(suiteFile, dir, digest string) (savedTrial, error) {
	raw, err := snapshotInput(suiteFile)
	if err != nil {
		return savedTrial{}, errTrialReplay
	}
	suite, err := parseSuite(raw)
	if err != nil {
		return savedTrial{}, errTrialReplay
	}
	var r trialReport
	var p trialPlan
	if trialEvidence(dir, "report.json", digest, &r) != nil || trialEvidence(dir, "plan.json", "", &p) != nil ||
		p.Suite != core.Digest(raw) || p.Version != 1 || p.Study != suite.Study || p.Approval != r.Approval || len(p.Cases) != len(suite.Cases) || len(r.Cases) != len(p.Cases) {
		return savedTrial{}, errTrialReplay
	}
	p.Approval = ""
	seal, err := json.Marshal(p)
	if err != nil || core.Digest(seal) != r.Approval {
		return savedTrial{}, errTrialReplay
	}
	totals := trialReport{Approval: r.Approval, Cases: r.Cases, Planned: p.Requests}
	totals.totals()
	if !reflect.DeepEqual(r, totals) || p.Requests != len(p.Cases)-r.NoChange || r.Unassessed < 0 {
		return savedTrial{}, errTrialReplay
	}
	return savedTrial{suite: suite, plan: p, report: r, input: filepath.Dir(suiteFile), dir: dir, digest: digest}, nil
}

func trialEvidence(dir, name, digest string, v any) error {
	path := filepath.Join(dir, name)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return errTrialReplay
	}
	raw, err := boundedFile(path, 32<<20)
	if err != nil || (name != "plan.json" && core.Digest(raw) != digest) {
		return errTrialReplay
	}
	if v == nil {
		return nil
	}
	if b, ok := v.(*[]byte); ok {
		*b = raw
		return nil
	}
	return strictjson.Decode(bytes.NewReader(raw), v, 32<<20)
}

func replayTrialCase(ctx context.Context, repo, input, dir string, index int, spec trialCase, job trialJob, row trialResult, b *batchChecker, reviews *[]omissionReview) (int, error) {
	stem := fmt.Sprintf("case-%02d", index+1)
	var diff []byte
	var receipt reviewReceipt
	if row.State != "delivered" || !hasID(row.Mission, "mission") || row.Candidate == nil || job.Owner == nil ||
		trialEvidence(dir, stem+".json", row.Receipt, &receipt) != nil || trialEvidence(dir, stem+".patch", row.Patch, &diff) != nil ||
		len(diff) > 128<<10 || trialEvidence(dir, stem+".bundle", row.Bundle, nil) != nil {
		return 0, errTrialReplay
	}
	p := job.Solve
	if p == nil || p.Goal != spec.Goal || p.TeamOnly != spec.TeamOnly || p.Source.Base != spec.Commit || !receipt.Verified ||
		receipt.Mission != row.Mission || receipt.Revision != 1 || receipt.Parent != spec.Commit || receipt.Fleet != nil ||
		receipt.Holdout == nil || receipt.Checker != p.Checker || receipt.PatchSHA256 != row.Patch || receipt.BundleSHA256 != row.Bundle {
		return 0, errTrialReplay
	}
	raw, err := snapshotInput(filepath.Join(input, spec.Plan+spec.Portfolio))
	if err != nil {
		return 0, errTrialReplay
	}
	var source intake.Receipt
	var data []byte
	if spec.Plan != "" {
		source, data, err = intake.Prepare(ctx, repo, spec.Commit, raw)
	} else {
		source, data, err = survey(ctx, repo, spec.Commit, raw, "", b)
	}
	if err != nil || !reflect.DeepEqual(source, p.Source) || !reflect.DeepEqual(source.Selection, receipt.Selection) || source.SHA256 != receipt.SourceSHA256 || source.SHA256 != core.Digest(data) {
		return 0, errTrialReplay
	}
	var sub project.Submission
	if strictjson.Decode(bytes.NewReader(data), &sub, 4<<20) != nil {
		return 0, errTrialReplay
	}
	pass, edits, err := verifyOffline(ctx, sub, string(diff), b)
	if err != nil || pass.requirePass() != nil || pass.Checker != receipt.Checker || pass.Patch != row.Patch || pass.ReviewHash != receipt.ReviewHash ||
		pass.Base != receipt.BaseHash || pass.Candidate != receipt.CandidateHash || pass.Checks.Digest != receipt.Suite || pass.Checks.Count != receipt.Checks ||
		source.Selection != nil && (pass.Scores == nil || !source.Selection.MatchesBaseline(pass.Scores.Baseline, pass.Checks)) {
		return 0, errTrialReplay
	}
	h, err := holdoutForInput(ctx, filepath.Join(input, spec.Holdout), data, pass.Checker, b)
	if err != nil || !reflect.DeepEqual(h.report, *job.Owner) {
		return 0, errTrialReplay
	}
	score, err := h.grade(ctx, sub.Snapshot, edits, pass)
	if err != nil || !reflect.DeepEqual(score, receipt.Holdout) || score.Passed == nil || !*score.Passed || score.Total != row.Examples || *row.Candidate != score.Total {
		return 0, errTrialReplay
	}
	baseline := 0
	for _, g := range score.Groups {
		baseline += g.Baseline
	}
	if baseline != row.Baseline {
		return 0, errTrialReplay
	}
	if reviews != nil {
		pass.Holdout = score
		info, err := checkOmissions(ctx, row.ID, sub, pass, edits, h)
		if err != nil {
			return 0, err
		}
		*reviews = append(*reviews, info)
	}
	return pass.Checks.Count, nil
}
