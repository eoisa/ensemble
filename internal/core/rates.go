package core

import (
	"fmt"
	"strings"

	"github.com/eoisa/ensemble/internal/project"
)

// RateSummary describes both ends of a measured distribution. Use exact
// server-computed ranks, which need not match rounded display percentages.
func RateSummary(b project.Baseline) string {
	if len(b.Rates) == 0 {
		return ""
	}
	label := b.Name
	if b.Filter != nil {
		label += fmt.Sprintf(" (%s = %s)", b.Filter.Column, b.Filter.Equals)
	}
	first, last := b.Rates[0], b.Rates[len(b.Rates)-1]
	fmtRate := func(r project.Rate) string {
		return fmt.Sprintf("%s at %s (%d/%d)", r.Group, r.Percent, r.Successes, r.Trials)
	}
	if len(b.Rates) == 1 {
		return label + " · " + fmtRate(first) + ". One group is available."
	}
	if first.Rank == last.Rank {
		return fmt.Sprintf("%s · All %d groups tie at %s.", label, len(b.Rates), first.Percent)
	}
	tied := func(r project.Rate) string {
		names := []string{}
		for _, v := range b.Rates {
			if v.Rank == r.Rank {
				names = append(names, v.Group)
			}
		}
		if len(names) == 1 {
			return fmtRate(r)
		}
		return strings.Join(names, ", ") + " tied at " + r.Percent
	}
	return label + " · Highest is " + tied(first) + ". Lowest is " + tied(last) + "."
}

// RankedMeasurement adds an explicit maximum and minimum to a complete,
// server-created table. It cannot confer authority on a peer's prose.
// Keep the original table unchanged in the immutable evidence record.
func (a Artifact) RankedMeasurement() string {
	b := a.Baseline
	if a.Author != "ensemble-system" || a.Kind != "baseline" || b == nil || len(b.Rates) == 0 || a.Body != b.Summary() || a.Base != b.Digest || a.Base == "" {
		return a.Body
	}
	return a.Body + "\n" + RateSummary(*b)
}
