// Package capacity recounts observed work intervals independently of scheduler
// slot occupancy. Neither a resident identity nor an in-flight call is proof.
package capacity

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/eoisa/isa-harness/internal/strictjson"
	"github.com/eoisa/isa-harness/internal/workset"
)

// Nanoseconds are offsets from a predeclared clock origin. The fixed window
// begins at zero. Negative offsets describe work already active at its start.
const (
	second   = int64(time.Second)
	day      = 86400 * second
	maxSpans = 5_000_000
)

type Owner struct {
	Tenant    string `json:"tenant"`
	Workspace string `json:"workspace"`
	Principal string `json:"principal"`
	Mission   string `json:"mission"`
}
type Window struct {
	Owner
	Corpus     workset.Profile `json:"corpus,omitzero"`
	Final      workset.Tally   `json:"final,omitzero"`
	Plan       Plan            `json:"plan,omitzero"`
	Target     int             `json:"target"`
	DurationNS int64           `json:"durationNs"`
	// Reject observations without explicit uncertainty and gap measurements.
	MaxGapNS    int64 `json:"maxGapNs"`
	Assignments int   `json:"assignments"`
}
type Assignment struct {
	Owner
	Job      *Evaluation `json:"job,omitempty"`
	PlanID   string      `json:"planId,omitempty"`
	ID       string      `json:"id"`
	Attempts []Attempt   `json:"attempts"`
}
type Attempt struct {
	Worker     string `json:"worker"`
	Role       string `json:"role"`
	Generation int    `json:"generation"`
	GrantedNS  int64  `json:"grantedNs"`
	// UntilNS is the earliest of expiry, cancellation, revocation or finish.
	UntilNS int64  `json:"untilNs"`
	Spans   []Span `json:"spans"`
}
type Span struct {
	Evidence string `json:"evidence"`
	StartNS  int64  `json:"startNs"`
	EndNS    int64  `json:"endNs"`
	// Pointers distinguish a measured zero from missing telemetry.
	UncertaintyNS *int64 `json:"uncertaintyNs"`
	MaxGapNS      *int64 `json:"maxGapNs"`
}

type Summary struct {
	Limits       *ShortfallLimits `json:"shortfallLimits,omitempty"`
	Coverage     *Coverage        `json:"coverage,omitempty"`
	Window       Window           `json:"window"`
	Population   int              `json:"distinctWorkersWithEvidence"`
	Accepted     int              `json:"eligibleIntervals"`
	Excluded     int              `json:"excludedIntervals"`
	Minimum      int              `json:"minimumActive"`
	Peak         int              `json:"peakActive"`
	Average      float64          `json:"averageActive"`
	ModelMean    float64          `json:"meanWorkersOnModels"`
	ToolMean     float64          `json:"meanWorkersOnTools"`
	BelowNS      int64            `json:"belowTargetNs"`
	FirstDip     *int64           `json:"firstDipNs,omitempty"`
	MeetsOverlap bool             `json:"meetsOverlap"`
	Trace        []int            `json:"perSecondMinima,omitempty"`
	Peaks        []int            `json:"perSecondPeaks,omitempty"`
	Shortfall    []int64          `json:"perSecondBelowTargetNs,omitempty"`
}

// A worker can be observed through more than one tool and in overlapping
// assignments. Merge its activity before combining counts across the fleet.
type edge struct {
	at            int64
	models, tools int32
}
type Ledger struct {
	gaps               *gapSample
	grants             []jobGrant
	verified           *workset.Prepared
	jobs               map[int]bool
	receipts           map[string]bool
	coverage           Coverage
	window             Window
	assignments        map[string]bool
	workers            map[string][]edge
	accepted, excluded int
}

func valid(s string) bool { return len(s) > 0 && len(s) <= 160 && strings.TrimSpace(s) == s }
func New(w Window) (*Ledger, error) {
	if !valid(w.Tenant) || !valid(w.Workspace) || !valid(w.Principal) || !valid(w.Mission) ||
		w.Target <= 0 || w.DurationNS <= 0 || w.DurationNS > day || w.MaxGapNS <= 0 || w.MaxGapNS > 60*second || w.Assignments <= 0 || w.Assignments > 1_000_000 {
		return nil, errors.New("invalid capacity manifest")
	}
	if err := w.checkPlan(); err != nil {
		return nil, err
	}
	l := &Ledger{window: w, workers: map[string][]edge{}, assignments: map[string]bool{}}
	return l, l.prepare()
}

// Add accepts all generations of a single, distinct assignment at once.
// A later grant permanently fences its predecessor, even if a stale runner
// reports a subsequent finish after losing its lease.
func (l *Ledger) Add(a Assignment) error {
	if a.PlanID != l.window.Plan.ID || a.Owner != l.window.Owner || !valid(a.ID) || l.assignments[a.ID] || len(l.assignments) >= l.window.Assignments {
		return errors.New("assignment scope, identity or cardinality mismatch")
	}
	spans := 0
	for i, v := range a.Attempts {
		if !valid(v.Worker) || v.Generation < 1 || v.GrantedNS < -day || v.UntilNS > 2*day || v.UntilNS < v.GrantedNS || i > 0 && (a.Attempts[i-1].Generation >= v.Generation || a.Attempts[i-1].GrantedNS > v.GrantedNS) {
			return errors.New("invalid or unordered lease")
		}
		spans += len(v.Spans)
	}
	if spans > maxSpans-l.accepted-l.excluded {
		return errors.New("interval limit exceeded")
	}
	if err := l.credit(a); err != nil {
		return err
	}
	l.assignments[a.ID] = true
	for i, v := range a.Attempts {
		until := v.UntilNS
		if i+1 < len(a.Attempts) {
			until = min(until, a.Attempts[i+1].GrantedNS)
		}
		for _, s := range v.Spans {
			l.excluded++
			if v.Role != "worker" || s.StartNS < -day || s.EndNS > 2*day || s.EndNS <= s.StartNS || s.UncertaintyNS == nil || *s.UncertaintyNS < 0 || *s.UncertaintyNS > day ||
				s.MaxGapNS == nil || *s.MaxGapNS < 0 || *s.MaxGapNS > l.window.MaxGapNS {
				continue
			}
			// Shrink the observed and permitted interval, then clip to the window.
			lo := max(int64(0), max(s.StartNS, v.GrantedNS)+*s.UncertaintyNS)
			hi := min(l.window.DurationNS, min(s.EndNS, until)-*s.UncertaintyNS)
			if lo >= hi {
				continue
			}
			var models, tools int32
			switch s.Evidence {
			case "provider_execution", "stream_output":
				models = 1
			case "runner_cpu", "runner_io", "test_progress":
				tools = 1
			default:
				continue
			}
			if l.gaps != nil {
				l.gaps.add(v.Worker, lo, hi, *s.MaxGapNS)
			}
			l.workers[v.Worker] = append(l.workers[v.Worker], edge{lo, models, tools}, edge{hi, -models, -tools})
			l.excluded--
			l.accepted++
		}
	}
	return nil
}

// classify returns two disjoint counts. Model work takes precedence if the
// same worker has trusted evidence in both categories at the same instant.
func classify(models, tools int32) (int32, int32) {
	if models > 0 {
		return 1, 0
	}
	if tools > 0 {
		return 0, 1
	}
	return 0, 0
}
func (l *Ledger) Summarize(trace bool) (Summary, error) {
	return l.summarize(trace, false)
}

// Timeline adds one entry per elapsed second, including any final partial
// second. It shares the authorization, clock margins and per-worker union
// with the ordinary summary. A duration is an integral, never a sample.
func (l *Ledger) Timeline() (Summary, error) {
	return l.summarize(true, true)
}

func (l *Ledger) summarize(trace, timeline bool) (Summary, error) {
	w := l.window
	if len(l.assignments) != w.Assignments {
		return Summary{}, errors.New("incomplete assignment manifest")
	}
	result := Summary{Window: w, Population: len(l.workers), Accepted: l.accepted, Excluded: l.excluded, Minimum: math.MaxInt}
	if l.jobs != nil {
		coverage, err := l.finish()
		if err != nil {
			return Summary{}, err
		}
		result.Coverage = &coverage
	}
	if trace {
		result.Trace = make([]int, (w.DurationNS+second-1)/second)
		if timeline {
			result.Peaks = make([]int, len(result.Trace))
			result.Shortfall = make([]int64, len(result.Trace))
		}
		for i := range result.Trace {
			result.Trace[i] = math.MaxInt
		}
	}
	// Equal endpoints are reduced as a single delta. No zero-width peak or
	// zero-width hole can be manufactured by ordering starts ahead of finishes.
	changes := map[int64]edge{w.DurationNS: {}}
	for _, edges := range l.workers {
		slices.SortFunc(edges, func(a, b edge) int {
			if a.at < b.at {
				return -1
			}
			if a.at > b.at {
				return 1
			}
			return 0
		})
		var models, tools int32
		for i := 0; i < len(edges); {
			at := edges[i].at
			m, t := classify(models, tools)
			for i < len(edges) && edges[i].at == at {
				models += edges[i].models
				tools += edges[i].tools
				i++
			}
			nextM, nextT := classify(models, tools)
			if nextM == m && nextT == t {
				continue
			}
			d := changes[at]
			d.models += nextM - m
			d.tools += nextT - t
			changes[at] = d
		}
	}
	times := make([]int64, 0, len(changes))
	for at := range changes {
		times = append(times, at)
	}
	slices.Sort(times)
	var last int64
	var models, tools int32
	var modelTime, toolTime float64
	for _, at := range times {
		if at > last {
			current := int(models + tools)
			result.Minimum = min(result.Minimum, current)
			result.Peak = max(result.Peak, current)
			if current < w.Target {
				if result.FirstDip == nil {
					first := last
					result.FirstDip = &first
				}
				result.BelowNS += at - last
			}
			modelTime += float64(models) * float64(at-last)
			toolTime += float64(tools) * float64(at-last)
			if trace {
				for i := last / second; i <= (at-1)/second; i++ {
					result.Trace[i] = min(result.Trace[i], current)
					if timeline {
						result.Peaks[i] = max(result.Peaks[i], current)
						if current < w.Target {
							result.Shortfall[i] += min(at, (i+1)*second) - max(last, i*second)
						}
					}
				}
			}
		}
		delta := changes[at]
		models += delta.models
		tools += delta.tools
		last = at
	}
	if timeline && result.BelowNS > 0 && result.Coverage != nil && result.Coverage.Complete && len(l.grants) == w.Corpus.Jobs {
		limits, err := splitShortfall(l.grants, w.DurationNS, w.Target, result.BelowNS)
		if err != nil {
			return Summary{}, err
		}
		result.Limits = limits
	}
	result.MeetsOverlap = result.BelowNS == 0
	result.Average = (modelTime + toolTime) / float64(w.DurationNS)
	result.ModelMean = modelTime / float64(w.DurationNS)
	result.ToolMean = toolTime / float64(w.DurationNS)
	return result, nil
}

// Recount reads one JSON manifest line followed by one line per assignment.
// Authorization and provenance must be established outside the input file.
// Recounts are measurements of supplied records, never capacity attestations.
func Recount(r io.Reader, trace bool) (Summary, error) {
	return RecountAgainst(r, trace, nil, "")
}

// RecountAgainst additionally compares protected job digests with a
// separately supplied corpus and optionally a previously saved plan ID.
func RecountAgainst(r io.Reader, trace bool, corpus *workset.Prepared, planID string) (Summary, error) {
	return recount(r, trace, false, corpus, planID, nil, nil)
}

// RecountTimeline uses the same validation as RecountAgainst and includes
// per-second peaks, time below target and, when possible, the limiting counts.
func RecountTimeline(r io.Reader, corpus *workset.Prepared, planID string) (Summary, error) {
	return recount(r, true, true, corpus, planID, nil, nil)
}

// Grades requires a delivered evaluation and a complete independently
// matched corpus before returning any counts for a separate checker run.
func Grades(r io.Reader, corpus *workset.Prepared, planID string) (Summary, map[int]int, error) {
	if corpus == nil {
		return Summary{}, nil, errors.New("supply the original corpus")
	}
	grades := map[int]int{}
	result, err := recount(r, false, false, corpus, planID, grades, nil)
	if err != nil {
		return Summary{}, nil, err
	}
	if result.Coverage == nil || !result.Coverage.Complete || len(grades) != corpus.Manifest().Jobs {
		return Summary{}, nil, errors.New("replay requires one settled grade for every registered job")
	}
	return result, grades, nil
}
func recount(r io.Reader, trace, timeline bool, corpus *workset.Prepared, planID string, grades map[int]int, gaps *gapSample) (Summary, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 4096), 8<<20)
	line := 0
	var l *Ledger
	for sc.Scan() {
		line++
		if err := strictjson.Object(sc.Bytes()); err != nil {
			return Summary{}, fmt.Errorf("capacity line %d: %w", line, err)
		}
		dec := json.NewDecoder(bytes.NewReader(sc.Bytes()))
		dec.DisallowUnknownFields()
		var err error
		if line == 1 {
			var w Window
			if err = dec.Decode(&w); err == nil {
				l, err = New(w)
				if err == nil {
					l.gaps = gaps
					err = l.compare(corpus, planID)
				}
			}
		} else {
			var a Assignment
			if err = dec.Decode(&a); err == nil {
				err = l.Add(a)
				if err == nil && grades != nil && a.Job != nil && a.Job.Passed != nil {
					grades[a.Job.Number] = *a.Job.Passed
				}
			}
		}
		if err != nil {
			return Summary{}, fmt.Errorf("capacity line %d: %w", line, err)
		}
		if dec.Decode(new(any)) != io.EOF {
			return Summary{}, fmt.Errorf("unexpected trailing data at line %d", line)
		}
	}
	if err := sc.Err(); err != nil {
		return Summary{}, err
	}
	if l == nil {
		return Summary{}, errors.New("missing manifest")
	}
	return l.summarize(trace, timeline)
}
