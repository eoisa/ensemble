package sandbox

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/eoisa/ensemble/internal/observed"
	"github.com/eoisa/ensemble/internal/workset"
)

// The driver starts a separate low-priority process for each variant.
// No wall-clock requirement belongs in a correctness or CI test.
func TestOnePolicyExecutor(t *testing.T) {
	if os.Getenv("ENSEMBLE_TEST_POLICY_TURNS") != "yes" {
		t.Skip("use make policy-turns")
	}
	if runtime.GOMAXPROCS(0) != 1 {
		t.Fatal("expected one scheduler thread")
	}
	if err := lowerCheckerPriority(); err != nil {
		t.Fatal(err)
	}
	const slots = 500
	const ticks = 32
	b, err := os.ReadFile("../../web/public/private-policy.ndjson")
	var d workset.Definition
	if err != nil || json.Unmarshal(b, &d) != nil {
		t.Fatal("read policy")
	}
	for _, a := range d.Matrix.Axes[5:] {
		a.Range[1] = ticks
	}
	d.Jobs, d.Cases = slots, 64*ticks*ticks*ticks
	b, err = json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	set, err := workset.Parse(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	table, err := set.Matrix().Compile(set.Manifest())
	if err != nil {
		t.Fatal(err)
	}
	program, err := table.CompilePolicy(set.Source())
	if err != nil {
		t.Fatal(err)
	}
	type sample struct {
		entry  workset.Entry
		checks int
		span   observed.Transit
		err    error
	}
	ready, start, done := make(chan bool, slots), make(chan struct{}), make(chan sample, slots)
	ctx := t.Context()
	for i := 1; i <= slots; i++ {
		entry, ok := set.Entry(i)
		if !ok {
			t.Fatal("missing job")
		}
		go func() {
			job := program.Start()
			capture := observed.PolicyCapture()
			ready <- true
			<-start
			began := time.Now()
			result := sample{entry: entry}
			result.err = table.WalkPolicy(entry, func(page *workset.PolicyPage) error {
				passed, part, err := checkPolicyPage(ctx, job, page)
				if err != nil {
					return err
				}
				capture.AppendSuite(part)
				result.checks += passed
				return nil
			})
			result.span = capture.Export(began, time.Now())
			done <- result
		}()
	}
	for range slots {
		<-ready
	}
	results := make([]sample, slots)
	began := time.Now()
	close(start)
	for i := range results {
		results[i] = <-done
	}
	elapsed := time.Since(began)
	var gaps []time.Duration
	seen := make(map[int]bool)
	total, excess := 0, 0
	for _, s := range results {
		if s.err != nil || s.checks != s.entry.Count || len(s.span.Parts) == 0 || seen[s.entry.Number] {
			t.Fatalf("unverified job %d with %d of %d comparisons %v", s.entry.Number, s.checks, s.entry.Count, s.err)
		}
		total += s.checks
		seen[s.entry.Number] = true
		var longest, previous time.Duration
		for i, p := range s.span.Parts {
			longest = max(longest, p.MaxGap)
			if i > 0 {
				gap := p.First - previous
				if gap <= observed.PolicyGap {
					t.Fatal("unexpected break in observed progress")
				}
				longest = max(longest, gap)
				excess++
			}
			previous = p.Last
		}
		gaps = append(gaps, longest)
	}
	if total != d.Cases {
		t.Fatal("missing comparisons")
	}
	slices.Sort(gaps)
	row, err := json.Marshal(struct {
		Jobs    int             `json:"jobs"`
		Checks  int             `json:"checks"`
		Elapsed time.Duration   `json:"elapsedNs"`
		Gaps    []time.Duration `json:"maxGapNsByRank"`
		Split   int             `json:"gapsOverLimit"`
	}{slots, total, elapsed, gaps, excess})
	if err != nil {
		t.Fatal(err)
	}
	fmt.Printf("ENSEMBLE_TURNS %s\n", row)
}
