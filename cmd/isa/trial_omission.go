package main

import (
	"context"
	"errors"
	"slices"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
	"github.com/eoisa/isa-harness/internal/providers"
)

var errFileChecks = errors.New("could not completely recheck the files of the accepted patch")

// One row per accepted case. The hashes always refer to the full delivery.
// No reduced patch, expected answer or private example leaves the checker.
type omissionReview struct {
	ID    string      `json:"id"`
	Patch string      `json:"patchSHA256"`
	Owner string      `json:"ownerSHA256"`
	Files []fileCheck `json:"files"`
}

type fileCheck struct {
	RemovedCall string `json:"removedDirectCall,omitempty"`
	Omitted     string `json:"omitted"`
	Protected   bool   `json:"protectedPassed"`
	Private     *bool  `json:"privatePassed,omitempty"`
	StillPasses bool   `json:"stillPasses"`
}

func checkOmissions(ctx context.Context, id string, src project.Submission, full checkReceipt, edits []project.Edit, owner *ownerHoldout) (omissionReview, error) {
	var zero omissionReview
	if owner == nil || src.Checks == nil || len(edits) == 0 || len(edits) > 4 || full.Scores == nil || !full.Scores.Valid(true) || !full.Verified ||
		full.Holdout == nil || full.Holdout.Passed == nil || !*full.Holdout.Passed ||
		full.Holdout.SHA256 != owner.report.SHA256 || full.Checker != owner.checker ||
		full.Checks.Digest != owner.suite || full.Base != owner.base || src.Hash() != full.Base ||
		!full.Checks.AllowsFiles(src.Snapshot, src.Checks.Helpers, edits) {
		return zero, errFileChecks
	}
	next, diff, err := src.Apply(edits)
	if err != nil || full.Patch != core.Digest([]byte(diff)) || full.Candidate != next.Hash() {
		return zero, errFileChecks
	}
	result := omissionReview{ID: id, Patch: full.Patch, Owner: full.Holdout.SHA256}
	for i, edit := range edits {
		if ctx.Err() != nil {
			return zero, ctx.Err()
		}
		test := fileCheck{Omitted: edit.Path,
			RemovedCall: providers.RemovedDirectCall(src.Snapshot, src.Checks.Path, src.Checks.Helpers, edit)}
		// With only one edit, the already rechecked, failing protected
		// baseline is exactly the snapshot without that file's change.
		if len(edits) > 1 {
			reduced := slices.Delete(slices.Clone(edits), i, i+1)
			subset, change, err := src.Apply(reduced)
			if err != nil || subset.Hash() == full.Candidate || subset.Hash() == full.Base {
				return zero, errFileChecks
			}
			pass, parsed, err := verifyOffline(ctx, src, change, owner.batch)
			if err != nil || pass.Checker != full.Checker || pass.Base != full.Base ||
				pass.Candidate != subset.Hash() || pass.Checks.Digest != full.Checks.Digest ||
				pass.Scores == nil || !pass.Scores.Valid(pass.Verified) ||
				pass.Scores.Baseline != full.Scores.Baseline || pass.Scores.Total != full.Scores.Total {
				return zero, errFileChecks
			}
			test.Protected = pass.Verified
			if test.Protected {
				h, err := owner.grade(ctx, src.Snapshot, parsed, pass)
				if err != nil || h == nil || h.Passed == nil || h.Total != full.Holdout.Total || h.SHA256 != result.Owner {
					return zero, errFileChecks
				}
				test.Private = h.Passed
				test.StillPasses = *h.Passed
			}
		}
		result.Files = append(result.Files, test)
	}
	return result, nil
}
