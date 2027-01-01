package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
	"github.com/eoisa/isa-harness/internal/sandbox"
	"github.com/eoisa/isa-harness/internal/strictjson"
)

const maxOfflineCases = 512
const maxOfflineBytes = 32 << 20

type batchChecker struct {
	pinned config.Evaluator
	runner *sandbox.Evaluator
}

type batchResult struct {
	Input    string         `json:"inputSHA256"`
	Verified int            `json:"verified"`
	Grades   []checkReceipt `json:"grades"`
}

func decodeOfflineCase(line []byte) (project.Submission, string, error) {
	var request struct {
		Source json.RawMessage `json:"source"`
		Patch  string          `json:"patch"`
	}
	var sub project.Submission
	// Use the ordinary source limit on each embedded document. Never
	// interpret an input field as a filename, environment key or command.
	if len(line) > 5<<20 || strictjson.Decode(bytes.NewReader(line), &request, 5<<20) != nil ||
		len(request.Patch) < 1 || len(request.Patch) > 128<<10 ||
		len(request.Source) > 4<<20 || strictjson.Decode(bytes.NewReader(request.Source), &sub, 4<<20) != nil {
		return sub, "", errors.New("expected a bounded source object and patch string")
	}
	return sub, request.Patch, nil
}

// Compile the same operator-owned WASM once per invocation. Verify
// authenticates the pinned module on every row and creates new instances
// and private streams for each baseline and candidate. Invalid evidence
// aborts the whole command before it emits a report.
func evaluateBatch(ctx context.Context, path string, out io.Writer) error {
	data, err := boundedFile(path, maxOfflineBytes)
	if err != nil {
		return err
	}
	lines := bytes.SplitN(bytes.TrimSuffix(data, []byte("\n")), []byte("\n"), maxOfflineCases+1)
	if len(lines) > maxOfflineCases || len(lines) == 1 && len(lines[0]) == 0 {
		return errors.New("expected 1 to 512 independent offline cases")
	}
	checker, err := localChecker()
	if err != nil {
		return err
	}
	runner, err := sandbox.OpenEvaluator(ctx, checker)
	if err != nil {
		return err
	}
	defer runner.Close()
	b := batchChecker{pinned: checker, runner: runner}
	result := batchResult{Input: core.Digest(data)}
	for i, line := range lines {
		if err := ctx.Err(); err != nil {
			return err
		}
		sub, diff, err := decodeOfflineCase(line)
		if err != nil {
			return fmt.Errorf("case %d: %w", i+1, err)
		}
		receipt, _, err := verifyOffline(ctx, sub, diff, &b)
		if err != nil {
			return fmt.Errorf("case %d could not be verified", i+1)
		}
		if receipt.Verified {
			result.Verified++
		}
		result.Grades = append(result.Grades, receipt)
	}
	if err := json.NewEncoder(out).Encode(result); err != nil {
		return err
	}
	if result.Verified != len(result.Grades) {
		return fmt.Errorf("%d of %d changes passed", result.Verified, len(result.Grades))
	}
	return nil
}

// A trial owns its compiled module from the start of planning through
// review. No worker, guest instance, inputs or grades are shared.
func openTrialChecker(ctx context.Context, size int) (*batchChecker, error) {
	if size < 4 {
		return nil, nil
	}
	return openCompiledChecker(ctx)
}

// Explicit use in a single offline review has the same lifetime and
// authentication rules. Never retry a failed or timed out trial here.
func openCompiledChecker(ctx context.Context) (*batchChecker, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c, err := localChecker()
	if err != nil {
		return nil, err
	}
	r, err := sandbox.OpenEvaluator(ctx, c)
	if err != nil {
		return nil, err
	}
	return &batchChecker{pinned: c, runner: r}, nil
}

func (b *batchChecker) close() {
	if b != nil && b.runner != nil {
		b.runner.Close()
		b.runner = nil
	}
}

func (b *batchChecker) match(c config.Evaluator) error {
	if b != nil && (b.runner == nil || b.pinned != c || b.runner.Digest() != c.Digest) {
		return errors.New("the local checker has changed or closed during evaluation")
	}
	return nil
}

// Callers authenticate the current checker from disk before each survey,
// protected review and group of owner checks.
func (b *batchChecker) baseline(ctx context.Context, c config.Evaluator) (*sandbox.Evaluator, func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if err := b.match(c); err != nil {
		return nil, nil, err
	}
	if b != nil {
		return b.runner, func() {}, nil
	}
	r, err := sandbox.OpenBaseline(ctx, c)
	if err != nil {
		return nil, nil, err
	}
	return r, r.Close, nil
}
