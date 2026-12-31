package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"

	"github.com/eoisa/isa-harness/internal/acceptance"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
	"github.com/eoisa/isa-harness/internal/strictjson"
)

// No holdout data is added to a submission, an API request or a Git tree.
// The owner supplies cases for one existing target. Every other property
// of the check, including helpers and the editable scope, comes from the
// approved submission.
type holdoutGroup struct {
	Name      string `json:"name"`
	Total     int    `json:"total"`
	Baseline  int    `json:"baseline"`
	Candidate *int   `json:"candidate,omitempty"`
}

type holdoutReport struct {
	SHA256 string         `json:"sha256"`
	Groups []holdoutGroup `json:"groups"`
	Total  int            `json:"total"`
	Rule   string         `json:"rule"`
	Passed *bool          `json:"passed,omitempty"`
}

type ownerHoldout struct {
	batch                *batchChecker
	report               holdoutReport
	checks               []project.FunctionChecks
	base, suite, checker string
}

var errHoldout = errors.New("owner acceptance checks failed. No review bundle was written")

// Refuse a missing or repeated file instead of silently dropping a
// release condition when parsing command-line options.
func holdoutFlag(f *flag.FlagSet) *string {
	var path string
	f.Func("holdout", "", func(s string) error {
		if path != "" || strings.TrimSpace(s) == "" {
			return errors.New("provide exactly one holdout file")
		}
		path = s
		return nil
	})
	return &path
}

func prepareHoldout(raw []byte, sub project.Submission) (*ownerHoldout, error) {
	if _, err := sub.Prepare(); err != nil {
		return nil, err
	}
	groups, err := acceptance.Parse(raw, sub.Snapshot, sub.Checks)
	if err != nil {
		return nil, err
	}
	info, err := sub.Checks.Inspect(sub.Snapshot)
	if err != nil {
		return nil, err
	}
	h := &ownerHoldout{base: sub.Hash(), suite: info.Digest, report: holdoutReport{
		SHA256: core.Digest(raw),
		Rule:   "Every additional example must pass on the candidate. These checks stay on this machine.",
	}}
	for _, g := range groups {
		h.checks = append(h.checks, g.Checks)
		h.report.Total += len(g.Checks.Cases)
		h.report.Groups = append(h.report.Groups, holdoutGroup{Name: g.Name, Total: len(g.Checks.Cases)})
	}
	return h, nil
}

func holdoutForInput(ctx context.Context, path string, data []byte, checker string, b *batchChecker) (*ownerHoldout, error) {
	var sub project.Submission
	if err := strictjson.Decode(bytes.NewReader(data), &sub, 4<<20); err != nil {
		return nil, errors.New("invalid reviewed submission")
	}
	return openHoldout(ctx, path, sub, checker, b)
}

// Mount only files in the approved snapshot. Candidate execution gets a
// separate checker instance and a fresh VM per case.
func (h *ownerHoldout) scores(ctx context.Context, s project.Snapshot) ([]int, error) {
	c, err := localChecker()
	if err != nil || c.Digest != h.checker {
		return nil, errors.New("owner acceptance checker has changed")
	}
	runner, release, err := h.batch.baseline(ctx, c)
	if err != nil {
		return nil, err
	}
	defer release()
	result := make([]int, len(h.checks))
	for i := range h.checks {
		n, err := runner.Baseline(ctx, s, &h.checks[i])
		if err != nil || n < 0 || n > len(h.checks[i].Cases) {
			return nil, fmt.Errorf("could not run owner acceptance group %d", i+1)
		}
		result[i] = n
	}
	return result, nil
}

func openHoldout(ctx context.Context, path string, sub project.Submission, checker string, b *batchChecker) (*ownerHoldout, error) {
	raw, err := boundedFile(path, 128<<10)
	if err != nil {
		return nil, errors.New("provide a regular owner acceptance file up to 128 KiB")
	}
	h, err := prepareHoldout(raw, sub)
	if err != nil {
		return nil, err
	}
	h.batch = b
	h.checker = checker
	scores, err := h.scores(ctx, sub.Snapshot)
	if err != nil {
		return nil, err
	}
	for i, n := range scores {
		h.report.Groups[i].Baseline = n
	}
	return h, nil
}

func (h *ownerHoldout) grade(ctx context.Context, s project.Snapshot, edits []project.Edit, r checkReceipt) (*holdoutReport, error) {
	candidate, _, err := s.Apply(edits)
	if err != nil || !r.Verified || r.Checker != h.checker || h.suite != r.Checks.Digest || s.Hash() != h.base || h.base != r.Base || candidate.Hash() != r.Candidate {
		return nil, errors.New("the change differs from the accepted evaluation scope")
	}
	scores, err := h.scores(ctx, candidate)
	if err != nil {
		return nil, err
	}
	report := h.report
	report.Groups = append([]holdoutGroup(nil), h.report.Groups...)
	ok := true
	for i, n := range scores {
		report.Groups[i].Candidate = &scores[i]
		ok = ok && n == report.Groups[i].Total
	}
	report.Passed = &ok
	return &report, nil
}
