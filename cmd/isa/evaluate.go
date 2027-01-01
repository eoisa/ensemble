package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
	"github.com/eoisa/isa-harness/internal/sandbox"
	"github.com/eoisa/isa-harness/internal/strictjson"
)

func boundedFile(path string, n int) ([]byte, error) {
	// Reject devices and named pipes before opening a file. Operators
	// can supply a link to a regular file, including projected volumes.
	before, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() || before.Size() < 1 || before.Size() > int64(n) {
		return nil, errors.New("expected a bounded regular file")
	}
	f, err := os.OpenFile(path, os.O_RDONLY|offlineFileFlags, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || !os.SameFile(before, info) || info.Size() != before.Size() {
		return nil, errors.New("expected a bounded regular file")
	}
	b, err := io.ReadAll(io.LimitReader(f, int64(n)+1))
	if err != nil || int64(len(b)) != info.Size() {
		return nil, errors.New("could not read input within its limit")
	}
	return b, nil
}

// Re-test a local export without assuming access to the original mission.
// Read only the operator's named inputs and the locally built checker.
// Neither the snapshot nor a patch can supply paths to test harnesses.
func evaluate(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 2 && args[0] == "--batch" {
		return evaluateBatch(ctx, args[1], out)
	}
	flags := flag.NewFlagSet("evaluate", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	compiled := flags.Bool("compiled", false, "use the compiled checker for this offline review")
	path := holdoutFlag(flags)
	if flags.Parse(args) != nil || flags.NArg() != 2 {
		return errors.New("use isa evaluate [--compiled] [--holdout FILE.json] SNAPSHOT.json CANDIDATE.patch or isa evaluate --batch CASES.ndjson")
	}
	args = flags.Args()
	b, err := boundedFile(args[0], 4<<20)
	if err != nil {
		return err
	}
	var sub project.Submission
	if err = strictjson.Decode(bytes.NewReader(b), &sub, 4<<20); err != nil {
		return err
	}
	diff, err := boundedFile(args[1], 128<<10)
	if err != nil {
		return err
	}
	var batch *batchChecker
	if *compiled {
		batch, err = openCompiledChecker(ctx)
		if err != nil {
			return err
		}
		defer batch.close()
	}
	receipt, edits, err := verifyOffline(ctx, sub, string(diff), batch)
	if err != nil {
		return err
	}
	if *path != "" && receipt.Verified {
		h, err := openHoldout(ctx, *path, sub, receipt.Checker, batch)
		if err != nil {
			return err
		}
		receipt.Holdout, err = h.grade(ctx, sub.Snapshot, edits, receipt)
		if err != nil {
			return err
		}
		if !*receipt.Holdout.Passed {
			receipt.Verified = false
			receipt.Summary = "Protected checks passed. Additional owner checks failed."
		}
	}
	if err = json.NewEncoder(out).Encode(receipt); err != nil {
		return err
	}
	return receipt.requirePass()
}

type checkReceipt struct {
	Holdout    *holdoutReport    `json:"holdout,omitempty"`
	Scores     *core.CheckScores `json:"scores,omitempty"`
	Mode       string            `json:"mode"`
	Verified   bool              `json:"verified"`
	Summary    string            `json:"summary"`
	Checker    string            `json:"checker"`
	Checks     project.CheckInfo `json:"checks"`
	Candidate  string            `json:"candidate"`
	Base       string            `json:"base"`
	Patch      string            `json:"patch"`
	ReviewHash string            `json:"reviewHash"`
}

func (r checkReceipt) requirePass() error {
	if r.Holdout != nil && (r.Holdout.Passed == nil || !*r.Holdout.Passed) {
		return errors.New("owner acceptance checks failed")
	}
	if !r.Verified {
		return errors.New("the change did not correct a failing baseline and pass every check")
	}
	return nil
}

// Reconstruct the canonical edit set before running the independent
// checker. A failing grade is still a valid result for isa evaluate.
func verifyOffline(ctx context.Context, sub project.Submission, diff string, b *batchChecker) (checkReceipt, []project.Edit, error) {
	values, err := sub.Prepare()
	if err != nil {
		return checkReceipt{}, nil, err
	}
	info, err := sub.Checks.Inspect(sub.Snapshot)
	if err != nil {
		return checkReceipt{}, nil, err
	}
	edits, next, err := info.ReadFiles(sub.Snapshot, sub.Checks.Helpers, diff)
	if err != nil {
		return checkReceipt{}, nil, err
	}
	checker, err := localChecker()
	if err != nil {
		return checkReceipt{}, nil, err
	}
	if err = b.match(checker); err != nil {
		return checkReceipt{}, nil, err
	}
	var runner *sandbox.Evaluator
	if b != nil {
		runner = b.runner
	}
	sub.ID = "offline"
	profile := config.Sandbox{Module: checker.Module, TestProgress: true, Digest: checker.Digest, Snapshot: sub.ID}
	j := core.Job{
		Mission:  core.Mission{LocalModel: core.DeviceModel, Mode: core.Local, Snapshot: sub.ID, Deliverable: "change", Checks: &info, Helpers: sub.Checks.Helpers},
		Task:     core.Task{Role: "verifier", Grant: core.Grant{Verify: true}, Provider: "local/wasi-function-checker"},
		Snapshot: sub.Snapshot, Checks: sub.Checks,
		Artifacts: []core.Artifact{{Base: sub.Hash(), Hash: next.Hash(), Edits: edits}},
	}
	r := runner.Verify(ctx, profile, j)
	if r.Failure != "" {
		return checkReceipt{}, nil, errors.New(r.Failure)
	}
	return checkReceipt{Mode: "offline", Scores: r.Scores, Verified: r.Verified, Summary: r.Action.Text, Checker: profile.Digest, Checks: info,
		Candidate: next.Hash(), Base: sub.Hash(), Patch: core.Digest([]byte(diff)), ReviewHash: project.ReviewHash(sub.Snapshot, info, values)}, edits, nil
}
