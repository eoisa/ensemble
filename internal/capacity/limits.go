package capacity

import (
	"errors"
	"slices"
)

// ShortfallLimits partitions time below target in a finished evaluation.
// The counts describe limits of the accepted evidence. They cannot establish
// why a worker stopped, nor whether an unobserved worker was computing.
type ShortfallLimits struct {
	JobsNS     int64 `json:"tooFewJobsNs"`
	GrantsNS   int64 `json:"tooFewGrantsNs"`
	ProgressNS int64 `json:"tooLittleProgressNs"`
}

type jobGrant struct{ start, end int64 }

// Every accepted test span fits inside one final grant. Each final grant
// belongs to a distinct job that can never earn credit after its grant ends.
// These nested upper bounds let us partition time exactly without changing
// the active-worker sweep or rounding a per-second trace.
func splitShortfall(grants []jobGrant, duration int64, target int, below int64) (*ShortfallLimits, error) {
	if duration <= 0 || target <= 0 || below < 0 || below > duration {
		return nil, errors.New("invalid shortfall")
	}
	starts := make([]int64, len(grants))
	ends := make([]int64, len(grants))
	clip := func(v int64) int64 { return min(duration, max(0, v)) }
	for i, g := range grants {
		if g.end < g.start {
			return nil, errors.New("reversed final grant")
		}
		starts[i], ends[i] = clip(g.start), clip(g.end)
	}
	slices.Sort(starts)
	slices.Sort(ends)
	var cutoff int64
	if len(ends) >= target {
		// Once the (jobs - target + 1)th grant ends, even granting every
		// remaining job immediately cannot reach the target.
		cutoff = ends[len(ends)-target]
	}
	var previous, short int64
	for i, j := 0, 0; previous < duration; {
		at := duration
		if i < len(starts) {
			at = min(at, starts[i])
		}
		if j < len(ends) {
			at = min(at, ends[j])
		}
		if i-j < target {
			short += at - previous
		}
		for i < len(starts) && starts[i] == at {
			i++
		}
		for j < len(ends) && ends[j] == at {
			j++
		}
		previous = at
	}
	ended := duration - cutoff
	if short < ended || short > below {
		return nil, errors.New("reported activity exceeds the final grant bounds")
	}
	return &ShortfallLimits{JobsNS: ended, GrantsNS: short - ended, ProgressNS: below - short}, nil
}
