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
	"regexp"
	"strings"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/intake"
	"github.com/eoisa/isa-harness/internal/project"
	"github.com/eoisa/isa-harness/internal/strictjson"
)

var trialUsage = errors.New("use isa trial --repo DIR --suite FILE.json --out NEW_DIR [--approve DIGEST]")
var trialSHA = regexp.MustCompile("^[0-9a-f]{40}$")
var trialFile = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,90}[.]json$")

type trialSuite struct {
	Version int         `json:"version"`
	Study   string      `json:"study"`
	Cases   []trialCase `json:"cases"`
}

type trialCase struct {
	ID        string `json:"id"`
	Commit    string `json:"commit"`
	Goal      string `json:"goal"`
	Plan      string `json:"plan,omitempty"`
	Portfolio string `json:"portfolio,omitempty"`
	Holdout   string `json:"holdout,omitempty"`
	TeamOnly  bool   `json:"teamOnly,omitempty"`
}

type trialOptions struct {
	repo, suite, out, approval string
}

func parseTrial(args []string) (trialOptions, error) {
	var o trialOptions
	flags := map[string]*string{"--repo": &o.repo, "--suite": &o.suite, "--out": &o.out, "--approve": &o.approval}
	for len(args) > 0 {
		to := flags[args[0]]
		if len(args) < 2 || to == nil || *to != "" || strings.TrimSpace(args[1]) == "" || strings.HasPrefix(args[1], "--") {
			return o, trialUsage
		}
		*to = args[1]
		args = args[2:]
	}
	if o.repo == "" || o.suite == "" || o.out == "" || o.approval != "" && len(o.approval) != 64 {
		return o, trialUsage
	}
	return o, nil
}

func parseSuite(raw []byte) (trialSuite, error) {
	var suite trialSuite
	if strictjson.Decode(bytes.NewReader(raw), &suite, 1<<20) != nil || suite.Version != 1 || !core.ValidID(suite.Study) || len(suite.Cases) < 1 || len(suite.Cases) > 32 {
		return trialSuite{}, errors.New("expected a version 1 trial with a study ID and 1 to 32 cases")
	}
	seen := map[string]bool{}
	for i, c := range suite.Cases {
		if !core.ValidID(c.ID) || seen[c.ID] || !trialSHA.MatchString(c.Commit) || !project.SafeText(c.Goal, 4000) || c.Goal == "" || c.Goal != strings.TrimSpace(c.Goal) ||
			(c.Plan == "") == (c.Portfolio == "") || !trialFile.MatchString(c.Plan+c.Portfolio) ||
			c.Holdout != "" && (!trialFile.MatchString(c.Holdout) || c.Holdout == c.Plan+c.Portfolio) || c.Plan != "" && c.Holdout == "" {
			return trialSuite{}, fmt.Errorf("check case %d, its unique ID, full commit, goal and adjacent JSON file names", i+1)
		}
		seen[c.ID] = true
	}
	return suite, nil
}

// Everything needed for an approved submission, including the owner tests,
// is held in memory. Individual solves never reopen a suite file after approval.
type trialJob struct {
	ID       string          `json:"id"`
	Solve    *solvePreview   `json:"solve,omitempty"`
	Owner    *holdoutReport  `json:"privateChecks,omitempty"`
	NoChange *intake.Receipt `json:"noChange,omitempty"`
	data     []byte
	checks   *ownerHoldout
}

type trialPlan struct {
	Version  int        `json:"version"`
	Study    string     `json:"study"`
	Suite    string     `json:"suiteSHA256"`
	Cases    []trialJob `json:"cases"`
	Requests int        `json:"missions"`
	Limit    int        `json:"maxModelTurns"`
	Approval string     `json:"approval,omitempty"`
}

func (c apiClient) planTrial(ctx context.Context, o trialOptions, raw []byte, suite trialSuite, b *batchChecker) (trialPlan, error) {
	var zero trialPlan
	plan := trialPlan{Version: 1, Study: suite.Study, Suite: core.Digest(raw)}
	var account string
	for i, test := range suite.Cases {
		job, err := c.planTrialCase(ctx, o, suite.Study, test, b)
		if err != nil {
			return zero, fmt.Errorf("case %d: %w", i+1, err)
		}
		if p := job.Solve; p != nil {
			identity := strings.Join([]string{p.Tenant, p.Workspace, p.Actor, p.Profile, p.Checker}, "/")
			if account != "" && account != identity {
				return zero, errors.New("the local workspace or model profile changed during review")
			}
			account = identity
			plan.Requests++
			plan.Limit += p.CallLimit
		}
		plan.Cases = append(plan.Cases, job)
	}
	body, err := json.Marshal(plan)
	if err != nil {
		return zero, err
	}
	plan.Approval = core.Digest(body)
	return plan, nil
}

func (c apiClient) planTrialCase(ctx context.Context, o trialOptions, study string, test trialCase, b *batchChecker) (trialJob, error) {
	job := trialJob{ID: test.ID}
	file := func(name string) string {
		if name == "" {
			return ""
		}
		return filepath.Join(filepath.Dir(o.suite), name)
	}
	source, data, err := solveSource(ctx, o.repo, test.Commit, file(test.Plan), file(test.Portfolio), o.out, b)
	if err != nil {
		return job, err
	}
	if source.Action == "no_change" {
		job.NoChange = &source
		return job, nil
	}
	if test.Holdout == "" {
		return job, errors.New("a change requires additional private examples")
	}
	// Never send a case name, study ID, suite hash or holdout digest to the
	// service. The command key depends on the run identity and public request,
	// so new private examples can regrade a delivery without another model run.
	run := "trial-" + core.Digest([]byte(study+"\n"+test.ID))
	p, err := c.previewSolve(ctx, source, test.Goal, run, test.TeamOnly)
	if err != nil {
		return job, err
	}
	h, err := holdoutForInput(ctx, file(test.Holdout), data, p.Checker, b)
	if err != nil {
		return job, err
	}
	report := h.report
	job.Solve = &p
	job.Owner = &report
	job.checks = h
	job.data = data
	return job, nil
}

func (c apiClient) trial(ctx context.Context, args []string, out, diagnostics io.Writer) error {
	o, err := parseTrial(args)
	if err != nil {
		return err
	}
	raw, err := snapshotInput(o.suite)
	if err != nil {
		return err
	}
	suite, err := parseSuite(raw)
	if err != nil {
		return err
	}
	b, err := openTrialChecker(ctx, len(suite.Cases))
	if err != nil {
		return err
	}
	defer b.close()
	plan, err := c.planTrial(ctx, o, raw, suite, b)
	if err != nil {
		return err
	}
	if o.approval == "" {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(plan)
	}
	if o.approval != plan.Approval {
		return errors.New("the suite, source, tests or destination changed. No upload attempted")
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if os.Mkdir(o.out, 0700) != nil {
		return errors.New("choose a new trial directory with an existing writable parent")
	}
	if err = saveTrial(o.out, "plan.json", plan); err != nil {
		return err
	}
	return c.runTrial(ctx, o, plan, out, diagnostics)
}

func saveTrial(dir, name string, result any) error {
	b, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return err
	}
	return writeSubmission(filepath.Join(dir, name), append(b, '\n'))
}
