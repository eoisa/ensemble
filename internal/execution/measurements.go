package execution

import (
	"fmt"
	"slices"
	"strings"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
)

// A deterministic task for customer-supplied aggregates. Only the server
// creates structured baselines. Ignore claims in text, including forum posts.
func compareRates(j core.Job) core.Outcome {
	var team []core.Assignment
	reports := map[string]string{}
	var summaries []string
	fail := func() core.Outcome {
		return step("block", "The measurement or its assignment changed. Check the original source.")
	}
	for _, a := range j.Artifacts {
		b := a.Baseline
		if b == nil {
			continue
		}
		if a.Kind != "baseline" || a.Author != "isa-system" || a.Mission != j.Mission.ID || a.Revision != j.Mission.Revision || a.Body != b.Summary() || len(b.Rates) == 0 || a.Base != b.Digest {
			return fail()
		}
		goal := "Compare all groups for " + a.ID
		if _, duplicate := reports[goal]; duplicate {
			return fail()
		}
		report := fmt.Sprintf("%s\n%s", b.Name, b.Summary())
		reports[goal] = report
		team = append(team, core.Assignment{Name: "Compare " + b.Name, Role: "analyst", Goal: goal})
		summaries = append(summaries, rangeSummary(*b))
	}
	if len(team) == 0 {
		return step("block", "Select a product source with a measurement before comparing rates.")
	}
	if j.Task.Role == "analyst" {
		if result, ok := reports[j.Task.Goal]; ok {
			return step("report", result)
		}
		return fail()
	}
	if j.Task.Role != "lead" {
		return fail()
	}
	if len(j.Children) == 0 {
		return fork("I’ll compare each measure using pooled counts. I’m assuming the supplied rows cover disjoint samples.", team...)
	}
	for _, c := range j.Children {
		expected, ok := reports[c.Goal]
		if !ok || c.State != "accepted" || c.Role != "analyst" || c.Output != expected {
			return fail()
		}
		delete(reports, c.Goal)
	}
	if len(reports) > 0 {
		return fail()
	}
	slices.Sort(summaries)
	return step("deliver", strings.Join(summaries, "\n\n")+"\n\nThese rates describe the selected samples. They cannot establish a cause. See Evidence for all groups, counts and filters.")
}

func rangeSummary(b project.Baseline) string {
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
