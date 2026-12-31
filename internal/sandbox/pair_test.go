package sandbox

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
)

func TestIsolatedPairChecker(t *testing.T)     { checkIsolatedPair(t, false) }
func TestIsolatedPreparedChecker(t *testing.T) { checkIsolatedPair(t, true) }

func pairJobs(t testing.TB) (config.Sandbox, []core.Job, []core.Job) {
	t.Helper()
	module := os.Getenv("ISA_TEST_INVITE_MODULE")
	if module == "" || testing.Short() {
		t.Skip("use make checker")
	}
	wasm, err := os.ReadFile(module)
	if err != nil {
		t.Fatal(err)
	}
	c := config.Sandbox{Module: module, TestProgress: true, Digest: core.Digest(wasm), Snapshot: "src_entry"}
	const file = "examples/intake/entry.js"
	raw, err := os.ReadFile("../../examples/intake/entry-plan.json")
	if err != nil {
		t.Fatal(err)
	}
	var s project.Submission
	if err = json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	code, err := os.ReadFile("../../" + file)
	if err != nil {
		t.Fatal(err)
	}
	s.Files = map[string]string{file: string(code)}
	s.Base = strings.Repeat("a", 40)
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := Detach(t.Context(), &Evaluator{}, data, false); err == nil || !strings.Contains(err.Error(), "pairStatements") {
		t.Fatal("unexpected connected profile", err)
	}
	s.ID = c.Snapshot
	info, err := s.Checks.Inspect(s.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	a := project.Edit{Path: file, Before: "  if (!verified && !accepted) return \"review\";\n", After: "  if (!verified || !accepted) return \"review\";\n"}
	b := project.Edit{Path: file, Before: "  if (taken > limit) return \"wait\";\n", After: "  if (taken >= limit) return \"wait\";\n"}
	both, ok := info.Pair(s.Snapshot, a, b)
	if !ok {
		t.Fatal("unrepresentable pair")
	}
	build := func(e project.Edit) core.Job {
		next, _, err := s.Apply([]project.Edit{e})
		if err != nil {
			t.Fatal(err)
		}
		return core.Job{
			Mission:  core.Mission{Mode: core.Local, LocalModel: core.DeviceModel, Snapshot: s.ID, Deliverable: "change", Checks: &info, Editable: []string{file}},
			Task:     core.Task{Role: "verifier", Grant: core.Grant{Verify: true}, Provider: "local/wasi-function-checker"},
			Snapshot: s.Snapshot, Checks: s.Checks, Artifacts: []core.Artifact{{Base: s.Hash(), Hash: next.Hash(), Edits: []project.Edit{e}}},
		}
	}
	third := both
	third.After = strings.Replace(third.After, "  return \"start\";", "  return \"skip\";", 1)
	forged := build(both)
	checks := *s.Checks
	checks.PairStatements = false
	forged.Checks = &checks
	blind := build(both)
	single := info
	single.PairStatements = false
	blind.Mission.Checks = &single
	return c, []core.Job{build(a), build(b), build(both)}, []core.Job{build(third), forged, blind}
}

func checkIsolatedPair(t *testing.T, prepared bool) {
	t.Helper()
	c, approved, rejected := pairJobs(t)
	var err error
	var runner *Evaluator
	if prepared {
		runner, err = OpenEvaluator(t.Context(), config.Evaluator{Module: c.Module, Digest: c.Digest})
		if err != nil {
			t.Fatal(err)
		}
		defer runner.Close()
	}
	verify := func(i int, job core.Job) {
		t.Helper()
		r := runner.Verify(t.Context(), c, job)
		if r.Failure != "" || r.Verified != (i == 2) || r.Scores == nil || *r.Scores != (core.CheckScores{Baseline: 20, Candidate: []int{44, 24, 48}[i], Total: 48}) || r.Tests[0].Empty() || r.Tests[1].Empty() {
			t.Errorf("edit %d: %s %v", i, r.Failure, r.Scores)
		}
	}
	var wg sync.WaitGroup
	for i, job := range approved {
		if prepared {
			wg.Go(func() { verify(i, job) })
		} else {
			verify(i, job)
		}
	}
	wg.Wait()
	if prepared {
		// A mapped checker can be replaced or removed after startup.
		// Its existing compiled representation is no longer sufficient.
		changed := c
		changed.Module = filepath.Join(t.TempDir(), "changed.wasm")
		if err := os.WriteFile(changed.Module, []byte("changed"), 0600); err != nil {
			t.Fatal(err)
		}
		r := runner.Verify(t.Context(), changed, approved[2])
		if r.Failure != errCheckerIdentity.Error() || r.Verified || r.Scores != nil {
			t.Fatal("stale authorization", r)
		}
		verify(2, approved[2])
	}
	for i, j := range rejected {
		r := runner.Verify(t.Context(), c, j)
		if r.Failure == "" || r.Scores != nil || r.Verified {
			t.Fatal("unchecked scope", i)
		}
	}
}

// BenchmarkPairVerification includes both baseline and candidate invocations,
// the authorization checks and module digest on each iteration. The prepared
// path accounts for compilation separately, as on a connected task worker.
func BenchmarkPairVerification(b *testing.B) {
	c, jobs, _ := pairJobs(b)
	for _, mode := range []string{"fresh", "prepared"} {
		b.Run(mode, func(b *testing.B) {
			var e *Evaluator
			var prep time.Duration
			if mode == "prepared" {
				start := time.Now()
				var err error
				e, err = OpenEvaluator(b.Context(), config.Evaluator{Module: c.Module, Digest: c.Digest})
				if err != nil {
					b.Fatal(err)
				}
				prep = time.Since(start)
				defer e.Close()
			}
			b.ReportAllocs()
			for b.Loop() {
				r := e.Verify(b.Context(), c, jobs[2])
				if !r.Verified || r.Scores == nil || *r.Scores != (core.CheckScores{Baseline: 20, Candidate: 48, Total: 48}) {
					b.Fatal("unexpected grade", r.Failure, r.Scores)
				}
			}
			b.ReportMetric(float64(prep.Microseconds())/1000, "ms/startup")
		})
	}
}
