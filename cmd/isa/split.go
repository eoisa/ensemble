package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/sandbox"
)

// Only digests and baseline totals go to stdout. Return absolute paths
// to neither CI logs nor the deployment configuration.
type splitReceipt struct {
	ObjectInput    bool   `json:"objectInput,omitempty"`
	PairStatements bool   `json:"pairStatements,omitempty"`
	Input          string `json:"inputSHA256"`
	Source         string `json:"sourceSHA256"`
	Private        string `json:"privateSHA256"`
	Review         string `json:"sourceReview"`
	Checker        string `json:"checkerSHA256"`
	Passed         int    `json:"passed"`
	Total          int    `json:"total"`
}

func splitSnapshot(ctx context.Context, args []string, out io.Writer) error {
	pair := len(args) > 0 && args[0] == "--pair-statements"
	if pair {
		args = args[1:]
	}
	if len(args) != 3 || args[0] != "--out" || args[1] == "" || args[1] == "-" || args[2] == "" {
		return errSnapshotUsage
	}
	data, err := snapshotInput(args[2])
	if err != nil {
		return err
	}
	profile, err := localChecker()
	if err != nil {
		return err
	}
	checker, err := sandbox.OpenBaseline(ctx, profile)
	if err != nil {
		return err
	}
	defer checker.Close()
	source, private, contract, err := sandbox.Detach(ctx, checker, data, pair)
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	dir := args[1]
	if os.Mkdir(dir, 0700) != nil {
		return errors.New("choose a new private directory for both outputs")
	}
	testFile := filepath.Join(dir, "verifier.json")
	if err := writeSubmission(testFile, private); err != nil {
		_ = os.Remove(dir)
		return err
	}
	if err := writeSubmission(filepath.Join(dir, "source.json"), source); err != nil {
		_ = os.Remove(testFile)
		_ = os.Remove(dir)
		return err
	}
	return json.NewEncoder(out).Encode(splitReceipt{ObjectInput: contract.Tests.ObjectFields != nil, PairStatements: contract.Tests.PairStatements, Input: core.Digest(data), Source: core.Digest(source),
		Private: core.Digest(private), Review: contract.Review, Checker: contract.Checker, Passed: contract.Baseline, Total: len(contract.Tests.Cases)})
}
