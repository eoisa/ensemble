package execution

import (
	"fmt"
	"slices"
	"strings"

	"github.com/eoisa/ensemble/internal/core"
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
		if a.Kind != "baseline" || a.Author != "ensemble-system" || a.Mission != j.Mission.ID || a.Revision != j.Mission.Revision || a.Body != b.Summary() || len(b.Rates) == 0 || a.Base != b.Digest {
			return fail()
		}
		goal := "Compare all groups for " + a.ID
		if _, duplicate := reports[goal]; duplicate {
			return fail()
		}
		report := fmt.Sprintf("%s\n%s", b.Name, b.Summary())
		reports[goal] = report
		team = append(team, core.Assignment{Name: "Compare " + b.Name, Role: "analyst", Goal: goal})
		summaries = append(summaries, core.RateSummary(*b))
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
