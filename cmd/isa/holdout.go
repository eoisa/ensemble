package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"strings"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
	"github.com/eoisa/isa-harness/internal/sandbox"
	"github.com/eoisa/isa-harness/internal/strictjson"
)

// No holdout data is added to a submission, an API request or a Git tree.
// The owner supplies cases for one existing target. Every other property
// of the check, including helpers and the editable scope, comes from the
// approved submission.
type holdoutFile struct {
	Path     string `json:"path"`
	Function string `json:"function"`
	Groups   []struct {
		Name  string                 `json:"name"`
		Cases []project.FunctionCase `json:"cases"`
	} `json:"groups"`
}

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

// Canonical scalar arguments rule out repeated tests even if input JSON
// used alternate whitespace, escapes, or a negative integer zero.
func prepareHoldout(raw []byte, sub project.Submission) (*ownerHoldout, error) {
	var file holdoutFile
	if err := strictjson.Decode(bytes.NewReader(raw), &file, 128<<10); err != nil {
		return nil, errors.New("invalid owner acceptance file")
	}
	if _, err := sub.Prepare(); err != nil {
		return nil, err
	}
	info, err := sub.Checks.Inspect(sub.Snapshot)
	if err != nil {
		return nil, err
	}
	if file.Path != info.Path || file.Function != info.Function || len(file.Groups) < 1 || len(file.Groups) > 8 {
		return nil, errors.New("provide 1 to 8 groups for the selected file and function")
	}
	h := &ownerHoldout{base: sub.Hash(), suite: info.Digest, report: holdoutReport{
		SHA256: core.Digest(raw),
		Rule:   "Every additional example must pass on the candidate. These checks stay on this machine.",
	}}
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
	if err := addInputs(sub.Checks.Cases); err != nil {
		return nil, err
	}
	names := map[string]bool{}
	for i, g := range file.Groups {
		if !core.ValidID(g.Name) || !project.SafeText(g.Name, 64) || names[g.Name] {
			return nil, errors.New("choose unique short identifiers for owner acceptance groups")
		}
		names[g.Name] = true
		h.report.Total += len(g.Cases)
		if h.report.Total > 96 {
			return nil, errors.New("supply at most 96 additional examples in total")
		}
		checks := *sub.Checks
		checks.Cases = g.Cases
		if _, err := checks.Inspect(sub.Snapshot); err != nil {
			return nil, fmt.Errorf("invalid acceptance group %d: %w", i+1, err)
		}
		if err := addInputs(checks.Cases); err != nil {
			return nil, err
		}
		h.checks = append(h.checks, checks)
		h.report.Groups = append(h.report.Groups, holdoutGroup{Name: g.Name, Total: len(g.Cases)})
	}
	return h, nil
}

func holdoutForInput(ctx context.Context, path string, data []byte, checker string) (*ownerHoldout, error) {
	var sub project.Submission
	if err := strictjson.Decode(bytes.NewReader(data), &sub, 4<<20); err != nil {
		return nil, errors.New("invalid reviewed submission")
	}
	return openHoldout(ctx, path, sub, checker)
}

// Mount only files in the approved snapshot. Candidate execution gets a
// separate checker instance and a fresh VM per case.
func (h *ownerHoldout) scores(ctx context.Context, s project.Snapshot) ([]int, error) {
	c, err := localChecker()
	if err != nil || c.Digest != h.checker {
		return nil, errors.New("owner acceptance checker has changed")
	}
	runner, err := sandbox.OpenBaseline(ctx, c)
	if err != nil {
		return nil, err
	}
	defer runner.Close()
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

func openHoldout(ctx context.Context, path string, sub project.Submission, checker string) (*ownerHoldout, error) {
	raw, err := boundedFile(path, 128<<10)
	if err != nil {
		return nil, errors.New("provide a regular owner acceptance file up to 128 KiB")
	}
	h, err := prepareHoldout(raw, sub)
	if err != nil {
		return nil, err
	}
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
