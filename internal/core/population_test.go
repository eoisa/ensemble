package core

import (
	"github.com/eoisa/ensemble/internal/project"
	"slices"
	"strings"
	"testing"
)

func TestExplicitPopulation(t *testing.T) {
	b := project.Measurement{Name: "Combined", Group: "route", Successes: "started", Trials: "visits", CSV: "period,route,started,visits\nlate,Direct,5,10\nearly,Partners,3,7"}
	c := b
	c.Name = "By month"
	c.Filter = &project.Filter{Column: "period", Equals: "late"}
	rows, err := (project.Submission{Snapshot: project.Snapshot{Name: "Example", Files: map[string]string{"product.md": "First use."}}, Measurements: []project.Measurement{b, c}}).Prepare()
	if err != nil {
		t.Fatal(err)
	}
	facts := func(rows []project.Baseline) []Artifact {
		var aa []Artifact
		for i, s := range rows {
			aa = append(aa, Artifact{ID: s.Name, Kind: "baseline", Title: "Measured " + s.Name, Body: s.Summary(), Baseline: &rows[i], Author: "ensemble-system", Base: s.Digest})
		}
		return aa
	}
	m := Mission{Mode: Local, LocalModel: DeviceModel, Deliverable: "report", Snapshot: "workspace"}
	a := facts(rows)
	for goal, want := range map[string]string{
		"Which completion metric should we repeat across all periods? Include everyone in the sample.": "rate_2",
		"USE ALL ROWS": "rate_2", "Compare starts?\nInclude all rows!": "rate_2",
		"What was the conversion rate? Use only rows where period = late.": "rate_1",
		"Use only rows where period = LATE.":                               "", "Use only rows where period = unknown.": "",
		"Do not include everyone in the sample.": "", "Do not use all rows.": "", "Is it wrong to say ‘Use all rows.’?": "",
		"Can we do that for the most recent period? Use all rows.": "",
		"Should the chart say Use all rows?":                       "", "Include all rows except returns.": "",
		"What rates do we see if we exclude late clicks? Include all rows.": "",
		"Use all rows. Use only rows where period = late.":                  "", "Compare all periods?": "",
		"What rate should we track? Include everyone in the sample. Then filter it.": "",
		"": ""} {
		m.Goal = goal
		opts := CheckOptions(m, a)
		if want == "" {
			if len(opts) != 2 || opts[0].PopulationFixed || opts[1].PopulationFixed {
				t.Errorf("%q unexpectedly constrained: %+v", goal, opts)
			}
		} else if len(opts) != 1 || !opts[0].PopulationFixed || opts[0].Key != want || !strings.Contains(opts[0].Summary(), "of 2 supplied rows") {
			t.Errorf("%q: %+v", goal, opts)
		}
		slices.Reverse(a)
		if !slices.Equal(opts, CheckOptions(m, a)) {
			t.Fatal("order affected the choice")
		}
	}
	m.Goal = "Use all rows."
	for _, mutate := range []func(*project.Baseline){
		func(r *project.Baseline) { r.Group = "other" }, func(r *project.Baseline) { r.Successes = "other" },
		func(r *project.Baseline) { r.Trials = "other" }, func(r *project.Baseline) { r.Digest = Digest([]byte("other")) },
		func(r *project.Baseline) { r.Filter = nil; r.Selected = r.Rows }, func(r *project.Baseline) { r.Rows++ }} {
		copy := slices.Clone(rows)
		mutate(&copy[1])
		if opts := CheckOptions(m, facts(copy)); len(opts) != 2 || opts[0].PopulationFixed {
			t.Fatal("ambiguous rate locked", opts)
		}
	}
}
