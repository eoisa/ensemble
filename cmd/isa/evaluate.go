package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
	"github.com/eoisa/isa-harness/internal/sandbox"
	"github.com/eoisa/isa-harness/internal/strictjson"
)

func boundedFile(path string, n int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > int64(n) {
		return nil, errors.New("expected a bounded regular file")
	}
	b, err := io.ReadAll(io.LimitReader(f, int64(n)+1))
	if err != nil || len(b) > n {
		return nil, errors.New("could not read input within its limit")
	}
	return b, nil
}

// Re-test a local export without assuming access to the original mission.
// Read only the operator's two named inputs and the locally built checker.
// Neither the snapshot nor a patch can supply paths to test harnesses.
func evaluate(ctx context.Context, args []string, out io.Writer) error {
	if len(args) != 2 {
		return errors.New("use isa evaluate SNAPSHOT.json CANDIDATE.patch")
	}
	b, err := boundedFile(args[0], 4<<20)
	if err != nil {
		return err
	}
	var sub project.Submission
	if err = strictjson.Decode(bytes.NewReader(b), &sub, 4<<20); err != nil {
		return err
	}
	if _, err = sub.Prepare(); err != nil {
		return err
	}
	info, err := sub.Checks.Inspect(sub.Snapshot)
	if err != nil {
		return err
	}
	diff, err := boundedFile(args[1], 128<<10)
	if err != nil {
		return err
	}
	edits, next, err := info.ReadFiles(sub.Snapshot, sub.Checks.Helpers, string(diff))
	if err != nil {
		return err
	}
	module, err := filepath.Abs(".local/inference/invitecheck.wasm")
	if err != nil {
		return err
	}
	wasm, err := boundedFile(module, 32<<20)
	if err != nil {
		return errors.New("build the protected guest with make checker from the repository root")
	}
	sub.ID = "offline"
	profile := config.Sandbox{Module: module, TestProgress: true, Digest: core.Digest(wasm), Snapshot: sub.ID}
	j := core.Job{
		Mission:  core.Mission{LocalModel: core.DeviceModel, Mode: core.Local, Snapshot: sub.ID, Deliverable: "change", Checks: &info, Helpers: sub.Checks.Helpers},
		Task:     core.Task{Role: "verifier", Grant: core.Grant{Verify: true}, Provider: "local/wasi-function-checker"},
		Snapshot: sub.Snapshot, Checks: sub.Checks,
		Artifacts: []core.Artifact{{Base: sub.Hash(), Hash: next.Hash(), Edits: edits}},
	}
	r := sandbox.Verify(ctx, profile, j)
	if r.Failure != "" {
		return errors.New(r.Failure)
	}
	if err = json.NewEncoder(out).Encode(map[string]any{
		"mode": "offline", "verified": r.Verified, "summary": r.Action.Text, "checker": profile.Digest, "checks": info,
		"candidate": next.Hash(), "base": sub.Hash(), "patch": core.Digest(diff),
	}); err != nil {
		return err
	}
	if !r.Verified {
		return errors.New("the change did not correct a failing baseline and pass every check")
	}
	return nil
}
