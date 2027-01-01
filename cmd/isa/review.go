package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/intake"
	"github.com/eoisa/isa-harness/internal/project"
	"github.com/eoisa/isa-harness/internal/strictjson"
)

type reviewReceipt struct {
	Fleet     *deliveryResult   `json:"fleet,omitempty"`
	Holdout   *holdoutReport    `json:"holdout,omitempty"`
	Selection *intake.Selection `json:"selection,omitempty"`
	intake.Bundle
	Mission       string `json:"mission"`
	Revision      int    `json:"revision"`
	Snapshot      string `json:"snapshot"`
	SourceSHA256  string `json:"sourceSHA256"`
	ReviewHash    string `json:"reviewHash"`
	Candidate     string `json:"candidate"`
	Verdict       string `json:"verdict"`
	BaseHash      string `json:"baseHash"`
	CandidateHash string `json:"candidateHash"`
	PatchSHA256   string `json:"patchSHA256"`
	BundleSHA256  string `json:"bundleSHA256"`
	Checks        int    `json:"checks"`
	Suite         string `json:"suite"`
	Checker       string `json:"checker"`
	Verified      bool   `json:"verified"`
}

var receiptID = regexp.MustCompile("^[a-z2-7]{26,64}$")

func hasID(value, prefix string) bool {
	tail, ok := strings.CutPrefix(value, prefix+"_")
	return ok && receiptID.MatchString(tail)
}

var noReview = errors.New("no current delivered function patch matches this review")

// Fetch only the server-selected candidate. Neither local input nor the
// Git checkout is sent back to the service, even on an error.
func (c apiClient) selected(ctx context.Context, id string) (core.ReviewPatch, error) {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	var v core.ReviewPatch
	res, err := c.send(ctx, "GET", "/v1/missions/"+id+"/patch?stamp=verdict", "", nil)
	if err != nil {
		return v, noReview
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || strictjson.Decode(res.Body, &v, 1<<20) != nil ||
		v.Mission != id || v.Revision < 1 || v.VerdictUnix <= 0 || !hasID(v.Snapshot, "src") ||
		!hasID(v.Candidate, "artifact") || !hasID(v.Verdict, "artifact") || v.Candidate == v.Verdict ||
		v.ReviewHash == "" || v.Diff == "" || len(v.Diff) > 128<<10 || v.Digest != core.Digest([]byte(v.Diff)) {
		return core.ReviewPatch{}, noReview
	}
	return v, nil
}

func (c apiClient) review(ctx context.Context, args []string, out io.Writer) error {
	f := flag.NewFlagSet("review", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	dir := f.String("repo", "", "")
	src := f.String("snapshot", "", "")
	expect := f.String("sha256", "", "")
	dest := f.String("out", "", "")
	holdout := holdoutFlag(f)
	if f.Parse(args) != nil || f.NArg() != 1 || !hasID(f.Arg(0), "mission") || *dir == "" || *src == "" || len(*expect) != 64 || *dest == "" {
		return errors.New("use isa review --repo DIR --snapshot SOURCE.json --sha256 DIGEST --out NEW.bundle [--holdout FILE.json] MISSION")
	}
	id := f.Arg(0)
	data, err := snapshotInput(*src)
	if err != nil {
		return err
	}
	sha := core.Digest(data)
	if sha != strings.ToLower(*expect) {
		return errors.New("reviewed snapshot SHA-256 differs")
	}
	var h *ownerHoldout
	if *holdout != "" {
		profile, err := localChecker()
		if err != nil {
			return err
		}
		h, err = holdoutForInput(ctx, *holdout, data, profile.Digest, nil)
		if err != nil {
			return err
		}
	}
	return c.reviewInput(ctx, *dir, *dest, id, data, nil, h, out)
}

type reviewSelection struct {
	// A trial can preserve the exact diff only after release for offline replay.
	acceptedPatch   *string
	fleet           *deliveryRun
	scope           solvePreview
	selection       *intake.Selection
	source, checker string
	revision        int
}

func (c apiClient) reviewInput(ctx context.Context, dir, dest, id string, data []byte, expected *reviewSelection, h *ownerHoldout, out io.Writer) error {
	sha := core.Digest(data)
	var sub project.Submission
	if strictjson.Decode(bytes.NewReader(data), &sub, 4<<20) != nil {
		return errors.New("invalid reviewed submission")
	}
	values, err := sub.Prepare()
	if err != nil {
		return err
	}
	checks, err := sub.Checks.Inspect(sub.Snapshot)
	if err != nil {
		return err
	}
	p, err := c.selected(ctx, id)
	if err != nil || (expected != nil && (p.Snapshot != expected.source || p.Revision != expected.revision)) || p.BaseHash != sub.Hash() || p.ReviewHash != project.ReviewHash(sub.Snapshot, checks, values) {
		return noReview
	}
	var batch *batchChecker
	if h != nil {
		batch = h.batch
	}
	receipt, edits, err := verifyOffline(ctx, sub, p.Diff, batch)
	if err != nil {
		return err
	}
	if err = receipt.requirePass(); err != nil {
		return err
	}
	var selection *intake.Selection
	if expected != nil && expected.selection != nil {
		selection = expected.selection
		if receipt.Scores == nil || selection.Checker != receipt.Checker || !selection.MatchesBaseline(receipt.Scores.Baseline, receipt.Checks) {
			return noReview
		}
	}
	if (expected != nil && receipt.Checker != expected.checker) || p.CandidateHash != receipt.Candidate || p.Digest != receipt.Patch || p.ReviewHash != receipt.ReviewHash {
		return noReview
	}
	var report *holdoutReport
	if h != nil {
		report, err = h.grade(ctx, sub.Snapshot, edits, receipt)
		if err != nil {
			return err
		}
		if !*report.Passed {
			again, err := c.selected(ctx, id)
			if err != nil || again != p {
				return noReview
			}
			if err = ctx.Err(); err != nil {
				return err
			}
			if err = json.NewEncoder(out).Encode(struct {
				Action  string         `json:"action"`
				Mission string         `json:"mission"`
				Patch   string         `json:"patchSHA256"`
				Holdout *holdoutReport `json:"holdout"`
			}{"withheld", id, p.Digest, report}); err != nil {
				return err
			}
			return errHoldout
		}
	}
	b, err := intake.PrepareBundle(ctx, dir, dest, id, p.Revision, p.ReviewHash, p.VerdictUnix, sub.Snapshot, edits)
	if err != nil {
		return err
	}
	var result *deliveryResult
	if expected != nil && expected.fleet != nil {
		next, diff, err := sub.Apply(edits)
		if err != nil || diff != p.Diff || next.Hash() != p.CandidateHash {
			return noReview
		}
		result, err = c.verifyDelivery(ctx, expected.scope, p.PatchExport, next, expected.fleet)
		if err != nil {
			return err
		}
	}
	// A reviewer may have opened an incident or withdrawn access while
	// checking. Refuse even a different valid verdict at the same revision.
	again, err := c.selected(ctx, id)
	if err != nil || again != p {
		return noReview
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if result != nil && !result.Passed {
		if err = json.NewEncoder(out).Encode(struct {
			Action  string          `json:"action"`
			Mission string          `json:"mission"`
			Fleet   *deliveryResult `json:"fleet"`
		}{"withheld", id, result}); err != nil {
			return err
		}
		return errDeliveryCheck
	}
	if err = writeSubmission(dest, b.Data); err != nil {
		return err
	}
	if expected != nil && expected.acceptedPatch != nil {
		*expected.acceptedPatch = p.Diff
	}
	return json.NewEncoder(out).Encode(reviewReceipt{
		Fleet: result, Holdout: report, Selection: selection, Bundle: b, Mission: p.Mission, Revision: p.Revision, Snapshot: p.Snapshot, SourceSHA256: sha,
		ReviewHash: p.ReviewHash, Candidate: p.Candidate, Verdict: p.Verdict, BaseHash: p.BaseHash,
		CandidateHash: p.CandidateHash, PatchSHA256: p.Digest, BundleSHA256: core.Digest(b.Data),
		Checks: checks.Count, Suite: checks.Digest, Checker: receipt.Checker, Verified: true,
	})
}
