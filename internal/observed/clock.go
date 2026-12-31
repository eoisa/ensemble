// Package observed turns local, monotonic output-arrival times into
// conservative intervals on a database clock. It never keeps output text.
package observed

import (
	"time"

	"github.com/eoisa/isa-harness/internal/capacity"
)

const MaxGap = time.Second

// PolicyGap splits the sequence at the actual comparison boundary. A
// single late comparison must not supply evidence over the stall.
const PolicyGap = 500 * time.Millisecond
const maxSegments = 192

// Sample bracketed one database clock read in the workspace transaction.
// A sample is not copied into a job or supplied by a model.
type Sample struct {
	local, database time.Time
	radius          time.Duration
}

func Bracket(sent, received, database time.Time) Sample {
	d := received.Sub(sent)
	if database.IsZero() || d < 0 || d > MaxGap {
		return Sample{}
	}
	return Sample{local: sent.Add(d / 2), database: database, radius: d/2 + time.Microsecond}
}

type sequence struct {
	first, last time.Time
	gap         time.Duration
}

type Capture struct {
	policy  bool
	parts   []sequence
	invalid bool
	transit time.Duration
}

func PolicyCapture() Capture { return Capture{policy: true} }
func (c Capture) gapLimit() time.Duration {
	if c.policy {
		return PolicyGap
	}
	return MaxGap
}

// Output records an observed nonempty text delta. Pings and empty frames
// cannot start, bridge or extend any interval.
func (c *Capture) Output(now time.Time) {
	if c.invalid {
		return
	}
	if len(c.parts) > 0 {
		prior := &c.parts[len(c.parts)-1]
		gap := now.Sub(prior.last)
		if gap < 0 {
			c.invalid = true
			return
		}
		if gap <= c.gapLimit() {
			prior.gap = max(prior.gap, gap)
			prior.last = now
			return
		}
	}
	if len(c.parts) == maxSegments {
		c.invalid = true
		return
	}
	c.parts = append(c.parts, sequence{first: now, last: now})
}

// Project aligns one invocation using clock reads before execution and at
// settlement. Estimate a guard interval at both ends using the full observed
// disagreement, both clock brackets and an extra margin. This is diagnostic
// telemetry, not a certificate of a remote provider's execution clock.
func (c Capture) Project(origin time.Time, before, after Sample) []capacity.Span {
	return c.project(origin, before, after, 4*time.Minute)
}

// ProjectMatrix retains the same clock guard and one-second gap tolerance.
// Only a timed, exhaustive evaluation may have a longer execution window.
func (c Capture) ProjectMatrix(origin time.Time, before, after Sample) []capacity.Span {
	return c.project(origin, before, after, time.Hour+time.Minute)
}
func (c Capture) project(origin time.Time, before, after Sample, limit time.Duration) []capacity.Span {
	if c.invalid || len(c.parts) == 0 || before.local.IsZero() || after.local.IsZero() || origin.IsZero() {
		return nil
	}
	elapsed := after.local.Sub(before.local)
	wall := after.database.Sub(before.database)
	if elapsed <= 0 || elapsed > limit || wall <= 0 || before.database.Before(origin) {
		return nil
	}
	skew := (elapsed - wall).Abs()
	// Allow a millisecond of scheduling uncertainty plus 100 parts per
	// million for drift within the interval. Discard discontinuities.
	uncertainty := before.radius + after.radius + skew + time.Millisecond + elapsed/10000 + c.transit
	if uncertainty > MaxGap {
		return nil
	}
	start := before.database.Sub(origin)
	end := after.database.Sub(origin)
	var spans []capacity.Span
	for _, s := range c.parts {
		if s.first.Before(before.local) || s.last.After(after.local) {
			return nil
		}
		lo := start + s.first.Sub(before.local)
		hi := min(end, start+s.last.Sub(before.local))
		if hi-lo <= 2*uncertainty || s.gap <= 0 {
			continue
		}
		margin, gap := uncertainty.Nanoseconds(), s.gap.Nanoseconds()
		spans = append(spans, capacity.Span{Evidence: "stream_output", StartNS: lo.Nanoseconds(), EndNS: hi.Nanoseconds(), MaxGapNS: &gap, UncertaintyNS: &margin})
	}
	return spans
}
func (c Capture) Empty() bool  { return c.invalid || len(c.parts) == 0 }
func (s Sample) At() time.Time { return s.database }

// AppendSuite joins ordered, completed pages from one continuous checker
// invocation. Preserve every gap across page boundaries. Once invalid,
// scheduling or a later page can never restore timing credit.
func (c *Capture) AppendSuite(page Capture) {
	if c.invalid || page.policy != c.policy || page.Empty() || page.transit != 0 || c.transit != 0 {
		c.invalid = true
		return
	}
	for _, next := range page.parts {
		if len(c.parts) > 0 {
			prior := &c.parts[len(c.parts)-1]
			gap := next.first.Sub(prior.last)
			if gap < 0 {
				c.invalid = true
				return
			}
			if gap <= c.gapLimit() {
				prior.last = next.last
				prior.gap = max(prior.gap, next.gap, gap)
				continue
			}
		}
		if len(c.parts) >= maxSegments {
			c.invalid = true
			return
		}
		c.parts = append(c.parts, next)
	}
}
