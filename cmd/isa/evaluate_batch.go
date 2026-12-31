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
