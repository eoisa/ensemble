package sandbox

import (
	"context"
	"io"
	"os"
	"time"

	"github.com/eoisa/isa-harness/internal/acceptance"
	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
)

// Owner examples are a separate mount. A valid detached contract cannot
// substitute for the extra suite, even when both use the same function.
func readOwnerExamples(c config.Sandbox) ([]byte, error) {
	if !c.ValidFunction() || c.Function == nil || c.Function.Holdout == nil {
		return nil, errContract
	}
	h := c.Function.Holdout
	const maxBytes = 128 << 10
	before, err := os.Lstat(h.File)
	if err != nil || !before.Mode().IsRegular() || before.Size() <= 0 || before.Size() > maxBytes {
		return nil, errContract
	}
	f, err := os.Open(h.File)
	if err != nil {
		return nil, errContract
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !os.SameFile(before, info) || !info.Mode().IsRegular() {
		return nil, errContract
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil || len(raw) > maxBytes || core.Digest(raw) != h.SHA256 {
		return nil, errContract
	}
	return raw, nil
}

func validateOwnerExamples(c config.Sandbox, contract *FunctionContract) error {
	raw, err := readOwnerExamples(c)
	if err != nil || acceptance.Validate(raw, &contract.Tests) != nil {
		return errContract
	}
	return nil
}

// CheckRelease is a read-only publication prerequisite. Only the worker
// receives private suites. Run all groups regardless of the first miss.
// Never return scores, guest output, filenames or input-dependent errors.
func CheckRelease(ctx context.Context, c config.Sandbox, d core.Dispatch) core.Result {
	unavailable := core.Result{Failed: true, Detail: "Owner checks unavailable"}
	if !d.CheckingHoldout() || c.Snapshot != d.Snapshot.ID || d.Candidate.Base != d.Snapshot.Hash() ||
		!d.Verdict.Passed || d.Verdict.Hash != d.Candidate.Hash || d.Verdict.Verifies != d.Candidate.ID ||
		d.Verdict.Base != d.Candidate.Base || d.Candidate.Author == d.Verdict.Author {
		return unavailable
	}
	contract, err := loadContract(c)
	if err != nil {
		return unavailable
	}
	j := core.Job{Mission: d.Mission, Task: core.Task{Provider: "wasi/approved-checker"}, Snapshot: d.Snapshot, Artifacts: []core.Artifact{d.Candidate}}
	if !contract.accepts(j, d.Candidate.Edits) {
		return unavailable
	}
	raw, err := readOwnerExamples(c)
	if err != nil {
		return unavailable
	}
	groups, err := acceptance.Parse(raw, d.Snapshot, &contract.Tests)
	if err != nil || len(groups) == 0 {
		return unavailable
	}
	patched, _, err := d.Snapshot.Apply(d.Candidate.Edits)
	if err != nil || patched.Hash() != d.Candidate.Hash {
		return unavailable
	}
	deadline, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	checker, err := OpenEvaluator(deadline, config.Evaluator{Module: c.Module, Digest: c.Digest})
	if err != nil {
		return unavailable
	}
	defer checker.Close()
	passed := true
	for _, g := range groups {
		if _, err := checker.Baseline(deadline, d.Snapshot, &g.Checks); err != nil {
			return unavailable
		}
		n, err := checker.Baseline(deadline, patched, &g.Checks)
		if err != nil {
			return unavailable
		}
		if n != len(g.Checks.Cases) {
			passed = false
		}
	}
	if deadline.Err() != nil {
		return unavailable
	}
	return d.HoldoutDecision(passed)
}
