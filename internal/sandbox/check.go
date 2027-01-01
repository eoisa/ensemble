// Package sandbox verifies proposals with an operator-provided WASI command.
// The guest can only see a read-only snapshot. Proposed build scripts are never invoked.
package sandbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"testing/fstest"
	"time"

	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/observed"
	"github.com/eoisa/ensemble/internal/project"
	"github.com/eoisa/ensemble/internal/strictjson"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
)

type result struct {
	ObjectInput bool   `json:"objectInput,omitempty"`
	Checks      int    `json:"checks"`
	Passed      int    `json:"passed"`
	Summary     string `json:"summary"`
}

func functionRequest(checks *project.FunctionChecks) ([]byte, error) {
	if checks.ObjectFields == nil {
		return json.Marshal(checks)
	}
	// A positional-only guest must see no top-level cases. Do not
	// let an older module silently grade the wrong call shape.
	return json.Marshal(struct {
		Object *project.FunctionChecks `json:"objectSuite"`
	}{checks})
}

func (r result) validFor(objectInput bool) bool {
	return r.ObjectInput == objectInput && r.Checks >= 1 && r.Checks <= 100000 &&
		r.Passed >= 0 && r.Passed <= r.Checks && project.SafeText(r.Summary, 1500)
}

type limited struct{ bytes.Buffer }

func (w *limited) Write(p []byte) (int, error) {
	if len(p)+w.Len() > 8192 {
		return 0, errors.New("output limit")
	}
	return w.Buffer.Write(p)
}
func readModule(c config.Sandbox) ([]byte, error) {
	f, err := os.Open(c.Module)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil || !stat.Mode().IsRegular() || stat.Size() > 32<<20 {
		return nil, errors.New("invalid WASI module file")
	}
	b, err := io.ReadAll(io.LimitReader(f, 32<<20))
	if err != nil || core.Digest(b) != c.Digest {
		return nil, errors.New("checker digest mismatch")
	}
	return b, nil
}
func Validate(c config.Sandbox) error { return validateChecker(c, true) }

// ValidateTaskChecker validates the ordinary verifier without reading
// the optional extra examples mounted only on a separate publisher.
func ValidateTaskChecker(c config.Sandbox) error { return validateChecker(c, false) }

func validateChecker(c config.Sandbox, owner bool) error {
	if !core.ValidID(c.Snapshot) {
		return errors.New("checker requires an approved snapshot ID")
	}
	if _, err := readModule(c); err != nil {
		return err
	}
	if c.Function != nil {
		contract, err := loadContract(c)
		if err == nil && owner && c.Function.Holdout != nil {
			return validateOwnerExamples(c, contract)
		}
		return err
	}
	return nil
}

var errPageTimeout = errors.New("checker exceeded its six-second limit")

func invoke(ctx context.Context, r wazero.Runtime, m wazero.CompiledModule, s project.Snapshot, checks *project.FunctionChecks) (result, error) {
	var grade result
	if err := s.Validate(); err != nil {
		return grade, err
	}
	fs := fstest.MapFS{}
	for p, text := range s.Files {
		if checks != nil && p != checks.Path && !slices.ContainsFunc(checks.Helpers, func(f project.FunctionTarget) bool { return f.Path == p }) {
			continue
		}
		fs[p] = &fstest.MapFile{Data: []byte(text), Mode: 0444}
	}
	var out limited
	config := wazero.NewModuleConfig().WithName("").WithArgs("verify").WithFS(fs).WithStdout(&out)
	objectInput := checks != nil && checks.ObjectFields != nil
	if checks != nil {
		data, err := functionRequest(checks)
		if err != nil {
			return grade, err
		}
		config = config.WithArgs("verify", "function").WithStdin(bytes.NewReader(data))
	}
	deadline, cancel := context.WithTimeoutCause(ctx, 6*time.Second, errPageTimeout)
	defer cancel()
	instance, err := r.InstantiateModule(deadline, m, config)
	if instance != nil {
		_ = instance.Close(ctx)
	}
	if context.Cause(deadline) == errPageTimeout {
		return grade, errPageTimeout
	}
	if err != nil {
		// Only a matching runtime cancellation can stand in for the
		// host's stop. Never turn a simultaneous guest failure into a
		// retry by overwriting its error with the parent context error.
		if stopped := deadline.Err(); stopped != nil && errors.Is(err, stopped) {
			return grade, stopped
		}
		return grade, err
	}
	if err = strictjson.Decode(bytes.NewReader(out.Bytes()), &grade, 8192); err != nil || !grade.validFor(objectInput) {
		return result{}, errors.New("checker returned invalid result")
	}
	return grade, deadline.Err()
}
func Verify(ctx context.Context, c config.Sandbox, j core.Job) core.Outcome {
	return (*Evaluator)(nil).Verify(ctx, c, j)
}

// Verify may reuse the compiled, operator-pinned checker already open in
// this workspace. The module file and contract are still authenticated on
// every call. Each invoke creates a new unnamed instance, filesystem,
// stdin, output and progress record. Never borrow a matrix child or start
// a different engine solely for this optimization.
func (e *Evaluator) Verify(ctx context.Context, c config.Sandbox, j core.Job) core.Outcome {
	if j.Task.Role != "verifier" || !j.Task.Grant.Verify || j.Snapshot.ID != c.Snapshot || len(j.Artifacts) != 1 {
		return core.Outcome{Failure: "No independent verification profile for this source"}
	}
	a := j.Artifacts[0]
	var contract *FunctionContract
	if c.Function != nil {
		tests, err := loadContract(c)
		if err != nil || !tests.accepts(j, a.Edits) {
			return core.Outcome{Failure: errContract.Error()}
		}
		contract = tests
		// Only this local verifier copy receives the private examples.
		j.Checks = &tests.Tests
	} else if j.Mission.SourceReview != "" || j.Mission.DetachedPair {
		return core.Outcome{Failure: errContract.Error()}
	} else if j.Checks != nil || j.Mission.Checks != nil || len(j.Mission.Helpers) != 0 {
		info, err := j.Checks.Inspect(j.Snapshot)
		if err != nil || j.Mission.Checks == nil || *j.Mission.Checks != info || !slices.Equal(j.Checks.Helpers, j.Mission.Helpers) || !info.AllowsFiles(j.Snapshot, j.Mission.Helpers, a.Edits) ||
			j.Task.Provider != "local/wasi-function-checker" || j.Task.Provider != j.Mission.DeviceChecker() || j.Mission.Snapshot != c.Snapshot || !c.TestProgress {
			return core.Outcome{Failure: "The protected checks or their authorized function changed"}
		}
	}
	candidate, _, err := j.Snapshot.Apply(a.Edits)
	if err != nil || a.Base != j.Snapshot.Hash() || candidate.Hash() != a.Hash {
		return core.Outcome{Failure: "Candidate integrity check failed"}
	}
	deadline, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var r wazero.Runtime
	var module wazero.CompiledModule
	if e != nil && e.digest == c.Digest && e.engine == "" && e.process == nil && e.lazy == nil && e.runtime != nil && e.module != nil {
		if _, err := readModule(c); err != nil {
			return core.Outcome{Failure: errCheckerIdentity.Error()}
		}
		r, module = e.runtime, e.module
	} else {
		r, module, err = openChecker(deadline, c)
		if err != nil {
			return core.Outcome{Failure: err.Error()}
		}
		defer r.Close(context.Background())
	}
	baseRun, patchedRun := deadline, deadline
	var baseSuite, patchedSuite suite
	if c.TestProgress {
		baseRun = context.WithValue(deadline, progressKey{}, &baseSuite)
		patchedRun = context.WithValue(deadline, progressKey{}, &patchedSuite)
	}
	before, err := invoke(baseRun, r, module, j.Snapshot, j.Checks)
	if errors.Is(err, errPageTimeout) {
		return core.Outcome{Failure: "Protected baseline checks reached the six-second execution limit without a grade"}
	}
	if err != nil {
		return core.Outcome{Failure: "Protected baseline checks did not return valid evidence"}
	}
	if contract != nil && (before.Passed != contract.Baseline || before.Checks != len(contract.Tests.Cases) || baseSuite.finish(before.Checks).Empty()) {
		return core.Outcome{Failure: errContract.Error()}
	}
	after, err := invoke(patchedRun, r, module, candidate, j.Checks)
	if errors.Is(err, errPageTimeout) {
		return core.Outcome{Action: core.Action{Kind: "verdict", Text: "The candidate reached the six-second execution limit without a grade"}}
	}
	if err != nil {
		return core.Outcome{Action: core.Action{Kind: "verdict", Text: "The candidate failed to return valid evidence"}}
	}
	var checks [2]observed.Capture
	if c.TestProgress && before.Checks == after.Checks {
		checks = [2]observed.Capture{baseSuite.finish(before.Checks), patchedSuite.finish(after.Checks)}
	}
	if j.Checks != nil && (before.Checks != len(j.Checks.Cases) || after.Checks != before.Checks || checks[0].Empty() || checks[1].Empty()) {
		return core.Outcome{Failure: "Missing required function checks"}
	}
	var scores *core.CheckScores
	if before.Checks == after.Checks {
		scores = &core.CheckScores{Baseline: before.Passed, Candidate: after.Passed, Total: before.Checks}
	}
	return core.Outcome{Tests: checks, Scores: scores,
		Action:   core.Action{Kind: "verdict", Text: fmt.Sprintf("Baseline %d/%d · Candidate %d/%d · %s · checker %s", before.Passed, before.Checks, after.Passed, after.Checks, after.Summary, c.Digest)},
		Verified: before.Checks == after.Checks && after.Passed == after.Checks && before.Passed < before.Checks,
	}
}

var errCheckerIdentity = errors.New("Checker identity could not be established")

func openChecker(ctx context.Context, c config.Sandbox) (wazero.Runtime, wazero.CompiledModule, error) {
	b, err := readModule(c)
	if err != nil {
		return nil, nil, errCheckerIdentity
	}
	return compileChecker(ctx, b, c.Digest, wazero.NewRuntimeConfigInterpreter())
}
func compileChecker(ctx context.Context, b []byte, digest string, config wazero.RuntimeConfig) (wazero.Runtime, wazero.CompiledModule, error) {
	r := wazero.NewRuntimeWithConfig(ctx, config.WithMemoryLimitPages(2048).WithCloseOnContextDone(true))
	fail := func(reason string) (wazero.Runtime, wazero.CompiledModule, error) {
		_ = r.Close(context.Background())
		return nil, nil, errors.New(reason)
	}
	if err := registerProgress(ctx, r, digest); err != nil {
		return fail("Unable to initialize the checker host")
	}
	if _, err := wasi_snapshot_preview1.Instantiate(ctx, r); err != nil {
		return fail("Unable to initialize WASI")
	}
	module, err := r.CompileModule(ctx, b)
	if err != nil {
		return fail("Checker compilation failed")
	}
	return r, module, nil
}
