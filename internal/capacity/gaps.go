package capacity

import (
	"cmp"
	"errors"
	"io"
	"slices"

	"github.com/eoisa/isa-harness/internal/workset"
)

// GapAnalysis only narrows the predeclared rule. Removing whole spans
// with larger measured gaps is conservative. The export cannot locate
// individual slow transitions within an accepted span.
type GapAnalysis struct {
	Bounds  []GapBound  `json:"wholeSpanBounds"`
	Support *GapSupport `json:"targetSupport,omitempty"`
}

type GapBound struct {
	MaxGapNS int64 `json:"maxGapNs"`
	Minimum  int   `json:"minimumActive"`
	BelowNS  int64 `json:"belowTargetNs"`
}

type GapSupport struct {
	Tightest GapBound `json:"tightest"`
	// With one nanosecond less tolerance, the target misses at this
	// offset. Omitted if the tightest supported gap is already zero.
	Witness *int64 `json:"firstMissWithOneNsLess,omitempty"`
}

// Signed worker numbers are local to this recount. An endpoint is
// recorded only after the regular eligibility and time checks pass.
type gapEndpoint struct {
	at, gap int64
	worker  int
}

type gapSample struct {
	ids    map[string]int
	events []gapEndpoint
	counts []int32
}

func (g *gapSample) add(worker string, start, end, gap int64) {
	id := g.ids[worker]
	if id == 0 {
		id = len(g.ids) + 1
		g.ids[worker] = id
	}
	g.events = append(g.events, gapEndpoint{start, gap, id}, gapEndpoint{end, gap, -id})
}

// Sort once and keep a reference count for each worker as the threshold
// changes. Overlaps across jobs and simultaneous finishes and starts
// cannot double-count a worker or create a zero-duration miss.
func (g *gapSample) at(w Window, gap int64) (GapBound, int64) {
	clear(g.counts)
	b := GapBound{MaxGapNS: gap, Minimum: len(g.counts) - 1}
	live := 0
	var prev int64
	first := int64(-1)
	measure := func(end int64) {
		if end <= prev {
			return
		}
		b.Minimum = min(b.Minimum, live)
		if live < w.Target {
			b.BelowNS += end - prev
			if first < 0 {
				first = prev
			}
		}
		prev = end
	}
	for _, e := range g.events {
		if e.gap > gap {
			continue
		}
		measure(e.at)
		if id := e.worker; id > 0 {
			if g.counts[id] == 0 {
				live++
			}
			g.counts[id]++
		} else {
			g.counts[-id]--
			if g.counts[-id] == 0 {
				live--
			}
		}
	}
	measure(w.DurationNS)
	return b, first
}

func (g *gapSample) analyze(s Summary) (*GapAnalysis, error) {
	w := s.Window
	slices.SortFunc(g.events, func(a, b gapEndpoint) int { return cmp.Compare(a.at, b.at) })
	g.counts = make([]int32, len(g.ids)+1)
	report := &GapAnalysis{}
	for _, pct := range []int64{25, 50, 60, 70, 80, 90, 100} {
		limit := w.MaxGapNS * pct / 100
		if len(report.Bounds) > 0 && report.Bounds[len(report.Bounds)-1].MaxGapNS == limit {
			continue
		}
		b, _ := g.at(w, limit)
		report.Bounds = append(report.Bounds, b)
	}
	last := report.Bounds[len(report.Bounds)-1]
	if last.Minimum != s.Minimum || last.BelowNS != s.BelowNS {
		return nil, errors.New("progress gap analysis disagrees with primary recount")
	}
	if last.Minimum < w.Target {
		return report, nil
	}
	// Coverage is monotone. Shrinking the limit can only remove evidence.
	lo, hi := int64(0), w.MaxGapNS
	for lo < hi {
		mid := lo + (hi-lo)/2
		b, _ := g.at(w, mid)
		if b.Minimum < w.Target {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	bound, _ := g.at(w, lo)
	report.Support = &GapSupport{Tightest: bound}
	if lo > 0 {
		_, first := g.at(w, lo-1)
		report.Support.Witness = &first
	}
	return report, nil
}

// RecountGaps reads a single export, including non-seekable input, using
// the same plan, workset, lease clipping and uncertainty as RecountAgainst.
func RecountGaps(r io.Reader, trace, timeline bool, corpus *workset.Prepared, planID string) (Summary, *GapAnalysis, error) {
	g := &gapSample{ids: make(map[string]int)}
	s, err := recount(r, trace || timeline, timeline, corpus, planID, nil, g)
	if err != nil {
		return Summary{}, nil, err
	}
	analysis, err := g.analyze(s)
	if err != nil {
		return Summary{}, nil, err
	}
	return s, analysis, nil
}
