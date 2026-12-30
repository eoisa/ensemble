package sandbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"regexp"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
	"github.com/eoisa/isa-harness/internal/strictjson"
	"github.com/eoisa/isa-harness/internal/workset"
)

const contractVersion = "isa-function-v1"
const contractLimit = 1 << 20

var errContract = errors.New("the private function tests or their approved source, checker or baseline do not match")
var fullCommit = regexp.MustCompile("^[0-9a-f]{40}$")

// FunctionContract stays in the operator's verifier mount. The connected
// workspace never needs a database copy or a provider-facing test payload.
type FunctionContract struct {
	Version  string                 `json:"version"`
	Review   string                 `json:"sourceReview"`
	Program  string                 `json:"programReview"`
	Checker  string                 `json:"checker"`
	Baseline int                    `json:"baseline"`
	Tests    project.FunctionChecks `json:"tests"`
}

// Detach checks the original again. Strip the suite before serializing
// the only file meant for import. Bind both the complete semantic import
// (including any measurement aggregates) and the worker's code projection.
func Detach(ctx context.Context, e *Evaluator, raw []byte, pair bool) (source, private []byte, contract FunctionContract, err error) {
	var s project.Submission
	if e == nil || strictjson.Decode(bytes.NewReader(raw), &s, 4<<20) != nil ||
		s.ID != "" || !fullCommit.MatchString(s.Base) || s.Checks == nil || len(s.Files) != len(s.Checks.Helpers)+1 {
		return nil, nil, contract, errors.New("expected a Git snapshot containing the checked function and its helpers")
	}
	if s.Checks.PairStatements != pair {
		return nil, nil, contract, errors.New("pairStatements must agree with the explicit --pair-statements approval")
	}
	values, err := s.Prepare()
	if err != nil {
		return nil, nil, contract, errContract
	}
	passed, err := e.Baseline(ctx, s.Snapshot, s.Checks)
	if err != nil || passed < 0 || passed >= len(s.Checks.Cases) || ctx.Err() != nil {
		return nil, nil, contract, errors.New("split requires a completed baseline with a reproduced failure")
	}
	contract = FunctionContract{Version: contractVersion, Checker: e.Digest(), Baseline: passed, Tests: *s.Checks,
		Review:  project.ReviewHash(s.Snapshot, project.CheckInfo{}, values),
		Program: project.ReviewHash(s.Snapshot, project.CheckInfo{}, nil)}
	s.Checks = nil
	source, err = json.Marshal(s)
	if err != nil || len(source) >= 4<<20 {
		return nil, nil, contract, errContract
	}
	private, err = json.Marshal(contract)
	if err != nil || len(private) >= contractLimit {
		return nil, nil, contract, errContract
	}
	return append(source, '\n'), append(private, '\n'), contract, nil
}

func loadContract(p config.Sandbox) (*FunctionContract, error) {
	if !p.ValidFunction() || p.Function == nil {
		return nil, errContract
	}
	pin := p.Function
	info, err := os.Lstat(pin.File)
	if err != nil || !info.Mode().IsRegular() || info.Size() > contractLimit {
		return nil, errContract
	}
	f, err := os.Open(pin.File)
	if err != nil {
		return nil, errContract
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, contractLimit+1))
	var v FunctionContract
	if err != nil || len(b) > contractLimit || core.Digest(b) != pin.SHA256 ||
		strictjson.Decode(bytes.NewReader(b), &v, contractLimit) != nil ||
		v.Tests.PairStatements != pin.PairStatements || v.Version != contractVersion || v.Review != pin.Review || v.Checker != p.Digest ||
		!workset.Fingerprint(v.Program) || len(v.Tests.Cases) < 2 || len(v.Tests.Cases) > 96 ||
		v.Baseline < 0 || v.Baseline >= len(v.Tests.Cases) {
		return nil, errContract
	}
	return &v, nil
}

func (v *FunctionContract) accepts(j core.Job, edits []project.Edit) bool {
	if v.Tests.PairStatements != j.Mission.DetachedPair || j.Mission.Mode != core.Connected || j.Mission.LocalModel != "" || j.Task.Provider != "wasi/approved-checker" ||
		j.Mission.Snapshot != j.Snapshot.ID || j.Mission.SourceReview != v.Review ||
		j.Checks != nil || j.Mission.Checks != nil || len(j.Mission.Helpers) != 0 ||
		!fullCommit.MatchString(j.Snapshot.Base) || len(j.Snapshot.Files) != len(v.Tests.Helpers)+1 ||
		v.Program != project.ReviewHash(j.Snapshot, project.CheckInfo{}, nil) {
		return false
	}
	info, err := v.Tests.Inspect(j.Snapshot)
	if err != nil || !info.AllowsFiles(j.Snapshot, v.Tests.Helpers, edits) {
		return false
	}
	if !v.Tests.PairStatements {
		return true
	}
	profile, ok := j.Mission.PairProfile()
	if !ok || profile.Path != info.Path || len(j.Artifacts) != 1 {
		return false
	}
	// The checker gets only the candidate and references. Check the
	// reconstructed statement count against those references even when
	// the candidate happens to pass. Core checks both component proofs.
	parts := j.Artifacts[0].Parts
	if info.Allows(j.Snapshot, edits) {
		return len(parts) == 0
	}
	if len(parts) != 2 {
		return false
	}
	seen := map[string]bool{}
	for _, part := range parts {
		for _, id := range []string{part.Patch, part.Verdict} {
			if !core.ValidID(id) || seen[id] {
				return false
			}
			seen[id] = true
		}
	}
	return true
}
