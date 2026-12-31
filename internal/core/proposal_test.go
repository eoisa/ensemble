package core

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/fixture"
	"github.com/eoisa/isa-harness/internal/project"
)

func TestReportCitesOnlyIssuedMeasurements(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := deviceMission(t, s, p, "report")
	take := func() Job {
		t.Helper()
		j, err := s.Claim(t.Context(), p.Scope, devicePrice)
		if err != nil {
			t.Fatal(err)
		}
		return j
	}
	for _, path := range []string{"events.csv", fixture.File} {
		j := take()
		if err := s.Complete(t.Context(), j, Outcome{Action: Action{Kind: "read", Path: path}, Observation: fixture.Observe(j.Snapshot, path)}); err != nil {
			t.Fatal(err)
		}
	}
	j := take()
	if len(j.Artifacts) != 2 {
		t.Fatal("expected data and behavior", len(j.Artifacts))
	}
	opts := CheckOptions(j.Mission, j.Artifacts)
	if len(opts) != 4 || opts[2].Key != "destination" {
		t.Fatal("expected 4 profiles", opts)
	}
	check := opts[2]
	var late Artifact
	mustWrite(t, s, p, func(tx *Tx) error {
		late = tx.artifact(j.Mission, j.Task, Artifact{Kind: "baseline", Title: "An after-the-fact observation", Body: "Do not include this late statement"})
		if _, _, _, err := tx.deviceReport(j.Mission, j.Task, "text", "unknown"); !errors.Is(err, ErrInvalid) {
			t.Fatal("unapproved measurement", err)
		}
		forged := j.Task
		forged.ID = ID("task")
		if _, _, _, err := tx.deviceReport(j.Mission, forged, "text", check.Key); !errors.Is(err, ErrDenied) {
			t.Fatal("mismatched assignment", err)
		}
		return nil
	})
	interpretation := "Sign-in is a candidate explanation."
	if err := s.Complete(t.Context(), j, Outcome{Action: Action{Kind: "deliver", Text: interpretation}, Measure: check.Key}); err != nil {
		t.Fatal(err)
	}
	d := inspect(t, s, p, id)
	if d.Mission.State != "delivered" || d.Mission.Candidate != "" || len(d.Effects) != 0 || len(d.Messages) < 2 {
		t.Fatal("unexpected state", d.Mission)
	}
	msg := d.Messages[len(d.Messages)-1]
	if msg.Kind != "result" || len(msg.Evidence) != 2 || slices.Contains(msg.Evidence, late.ID) || msg.Text != d.Mission.Result || strings.Contains(msg.Text, late.Body) {
		t.Fatal("bad links", msg)
	}
	for _, a := range j.Artifacts {
		if !slices.Contains(msg.Evidence, a.ID) || !strings.Contains(msg.Text, a.Body) {
			t.Fatal("missing cited observation", a.ID)
		}
	}
	for _, path := range []string{"events.csv", fixture.File} {
		if strings.Count(msg.Text, "Source · "+path+"\n") != 1 {
			t.Fatal("missing or duplicate source", msg.Text)
		}
	}
	if !strings.HasSuffix(msg.Text, check.Summary()) || strings.Contains(msg.Text, interpretation) || !strings.HasPrefix(msg.Text, "Lead recommendation · "+check.Title) || msg.Evidence[0] != check.Basis {
		t.Fatal("measurement and proposal are not separate", msg.Text)
	}
	if !slices.ContainsFunc(d.Artifacts, func(a Artifact) bool {
		return a.Kind == "report" && a.Author == j.Task.Attempt && a.Body == msg.Text && a.Proposal != nil && *a.Proposal == check
	}) {
		t.Fatal("proposal not attached to lead report")
	}
}

func TestCheckNeedsObservedData(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := deviceMission(t, s, p, "report")
	j, err := s.Claim(t.Context(), p.Scope, devicePrice)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Complete(t.Context(), j, Outcome{Action: Action{Kind: "deliver", Text: "Guess."}, Measure: "destination"}); err != nil {
		t.Fatal(err)
	}
	d := inspect(t, s, p, id)
	if d.Mission.State == "delivered" || len(d.Artifacts) > 0 || len(d.Effects) > 0 || d.Mission.Result != "" {
		t.Fatal("unobserved proposal was accepted")
	}
}

func TestApprovedCheckDefinitions(t *testing.T) {
	m := Mission{Mode: Local, LocalModel: DeviceModel, Deliverable: "report", Snapshot: fixture.Source().ID}
	data := Artifact{ID: "first", Kind: "baseline", Title: "Measured baseline · events.csv"}
	behavior := Artifact{ID: "second", Kind: "baseline", Title: "Measured baseline · " + fixture.File}
	if opts := CheckOptions(m, []Artifact{data, data}); len(opts) != 2 || opts[0].Key != "activation" || opts[1].Key != "experiment" || opts[0].Basis != "first" {
		t.Fatal(opts)
	}
	if opts := CheckOptions(m, []Artifact{behavior}); len(opts) != 2 || opts[0].Key != "denials" || opts[1].Key != "destination" || opts[1].Basis != "second" {
		t.Fatal(opts)
	}
	m.Snapshot = "workspace_source"
	if len(CheckOptions(m, []Artifact{data, behavior})) > 0 {
		t.Fatal("example profiles appeared on another source")
	}
	submission := project.Submission{Snapshot: project.Snapshot{Name: "Example", Files: map[string]string{"product.md": "First use."}}, Measurements: []project.Measurement{
		{Name: "Current", Group: "route", Successes: "started", Trials: "visits", Filter: &project.Filter{Column: "period", Equals: "late"}, CSV: "period,route,started,visits\nlate,Direct,5,10\nearly,Partners,3,7"},
		{Name: "All periods", Group: "route", Successes: "started", Trials: "visits", CSV: "period,route,started,visits\nlate,Direct,5,10\nearly,Partners,3,7"},
	}}
	tables, err := submission.Prepare()
	if err != nil {
		t.Fatal(err)
	}
	var facts []Artifact
	for i, b := range tables {
		facts = append(facts, Artifact{ID: b.Name, Kind: "baseline", Title: "Table " + b.Name, Body: b.Summary(), Baseline: &tables[i], Author: "isa-system", Base: b.Digest})
	}
	profiles := CheckOptions(m, facts)
	if len(profiles) != 2 || profiles[0].Key != "rate_1" || profiles[0].Basis != "All periods" || profiles[1].Key != "rate_2" || profiles[1].Basis != "Current" || !strings.Contains(profiles[1].Population, "period equal to late") || !strings.Contains(profiles[1].Population, "“visits”") || !strings.Contains(profiles[1].Success, "“started”") {
		t.Fatal(profiles)
	}
	slices.Reverse(facts)
	if !slices.Equal(CheckOptions(m, facts), profiles) {
		t.Fatal("review choice changed with evidence order")
	}
	for _, change := range []func(*Artifact){
		func(a *Artifact) { a.Base = "unrelated" },
		func(a *Artifact) { a.Kind = "finding" },
		func(a *Artifact) { a.Body = "other counts" },
		func(a *Artifact) { a.Author = "peer" },
		func(a *Artifact) { a.Baseline = nil },
	} {
		bad := facts[0]
		change(&bad)
		if len(CheckOptions(m, []Artifact{bad})) > 0 {
			t.Fatal("unapproved measurement")
		}
	}
	m.Mode = Connected
	if len(CheckOptions(m, facts)) > 0 {
		t.Fatal("device selection enabled on a different route")
	}
}

func TestDeviceReportUsesOnlyFinalTables(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	var id string
	mustWrite(t, s, p, func(tx *Tx) error {
		src, err := tx.ImportSubmission(project.Submission{Snapshot: project.Snapshot{Name: "Signup data", Files: map[string]string{"product.md": "First access."}}, Measurements: []project.Measurement{
			{Name: "Current", Group: "route", Successes: "started", Trials: "visits", Filter: &project.Filter{Column: "period", Equals: "late"}, CSV: "period,route,started,visits\nlate,Direct,5,10\nearly,Partners,3,7"},
			{Name: "All periods", Group: "route", Successes: "started", Trials: "visits", CSV: "period,route,started,visits\nlate,Direct,5,10\nearly,Partners,3,7"},
		}})
		if err != nil {
			return err
		}
		r, err := tx.Create(NewMission{Mode: Local, Binding: Digest([]byte("checker")), Snapshot: src.ID, LocalModel: DeviceModel, Goal: "Which rate can we measure again?", Deliverable: "report"})
		id = r.ID
		return err
	})
	j, err := s.Claim(t.Context(), p.Scope, devicePrice)
	if err != nil || len(j.Artifacts) != 2 {
		t.Fatal(err, len(j.Artifacts))
	}
	options := CheckOptions(j.Mission, j.Artifacts)
	if len(options) != 2 || options[1].Key != "rate_2" {
		t.Fatal(options)
	}
	var a, absent Artifact
	for _, v := range j.Artifacts {
		if v.ID == options[1].Basis {
			a = v
		} else {
			absent = v
		}
	}
	full, ok := j.DeviceMeasurementIn(a.Title, a.RankedMeasurement())
	if !ok || !full.Ranked || full.Artifact != a.ID {
		t.Fatal(full)
	}
	j.Request = billingRequest()
	j.Request.Bytes = 2048
	for _, f := range []func(*MeasurementInput){
		func(v *MeasurementInput) { v.Artifact = absent.ID },
		func(v *MeasurementInput) { v.Turn = 1 },
		func(v *MeasurementInput) { v.Bytes-- },
		func(v *MeasurementInput) { v.Ranked = false },
	} {
		part := full
		f(&part)
		j.Request.Measurements = []MeasurementInput{part}
		if _, err := s.CheckIn(t.Context(), []Job{j}); !errors.Is(err, ErrInvalid) {
			t.Fatal("approved a different table", part, err)
		}
	}
	j.Request.Measurements = []MeasurementInput{full}
	if _, err := s.CheckIn(t.Context(), []Job{j}); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		if _, _, _, err := tx.deviceReport(j.Mission, j.Task, "not supported", "rate_1"); !errors.Is(err, ErrInvalid) {
			t.Fatal("renumbered omitted table", err)
		}
		scoped := j.Mission
		scoped.Goal = "Use all rows."
		for _, key := range []string{"rate_1", "rate_2", ""} {
			if _, _, _, err := tx.deviceReport(scoped, j.Task, "latest", key); !errors.Is(err, ErrInvalid) {
				t.Fatal("delivered wrong or omitted population", key, err)
			}
		}
		scoped.Goal = "Use only rows where period = late."
		if _, refs, proposal, err := tx.deviceReport(scoped, j.Task, "select the correct group", "rate_2"); err != nil || proposal == nil || !proposal.PopulationFixed || !slices.Equal(refs, []string{a.ID}) {
			t.Fatal("matching population unavailable", err)
		}

		if refs := tx.assumptionSources(j.Mission, j.Task); !slices.Equal(refs, []string{a.ID}) {
			t.Fatal("wrong planning sources", refs)
		}
		return nil
	})
	if err := s.Complete(t.Context(), j, Outcome{Action: Action{Kind: "deliver", Text: "Consider repeating this comparison."}, Measure: "rate_2"}); err != nil {
		t.Fatal(err)
	}
	d := inspect(t, s, p, id)
	msg := d.Messages[len(d.Messages)-1]
	if !slices.Equal(msg.Evidence, []string{a.ID}) || !strings.Contains(msg.Text, a.RankedMeasurement()) || strings.Contains(msg.Text, absent.Body) {
		t.Fatal("omitted table leaked into result", msg)
	}
}

func TestDeviceReportCannotCiteOmittedObservation(t *testing.T) {
	for _, name := range []string{"absent", "excerpt", "observation"} {
		t.Run(name, func(t *testing.T) {
			s := database(t)
			p := seed(t, s)
			deviceMission(t, s, p, "report")
			next := func() Job {
				t.Helper()
				j, err := s.Claim(t.Context(), p.Scope, devicePrice)
				if err != nil {
					t.Fatal(err)
				}
				return j
			}
			j := next()
			const path = "events.csv"
			if err := s.Complete(t.Context(), j, Outcome{Action: Action{Kind: "read", Path: path}, Observation: fixture.Observe(j.Snapshot, path)}); err != nil {
				t.Fatal(err)
			}
			j = next()
			if len(j.Artifacts) != 1 || len(j.Task.Reads) != 1 {
				t.Fatal("missing issued evidence")
			}
			a := j.Artifacts[0]
			j.Request = billingRequest()
			j.Request.Bytes = 2048
			switch name {
			case "excerpt":
				r := j.Task.Reads[0]
				j.Request.Files = []FileRange{{Turn: r.Turn, Bytes: 10, Digest: Digest([]byte(j.Snapshot.Files[path][:10]))}}
			case "observation":
				part, ok := j.ObservationIn(a.Title, a.Body)
				if !ok {
					t.Fatal("observation missing")
				}
				j.Request.Observations = []ObservationInput{part}
			}
			if _, err := s.CheckIn(t.Context(), []Job{j}); err != nil {
				t.Fatal(err)
			}
			mustWrite(t, s, p, func(tx *Tx) error {
				result, refs, _, err := tx.deviceReport(j.Mission, j.Task, "Investigate the cause.", "")
				if name == "absent" {
					if !errors.Is(err, ErrInvalid) {
						t.Fatal("unsupported interpretation", result, err)
					}
				} else if err != nil {
					t.Fatal(err)
				}
				if name == "excerpt" && (!strings.Contains(result, "events.csv · 0–9 of") || len(refs) != 0 || strings.Contains(result, a.Body)) {
					t.Fatal("incorrect excerpt", result, refs)
				}
				if name == "observation" && (!slices.Equal(refs, []string{a.ID}) || !strings.Contains(result, a.Body)) {
					t.Fatal("missing observation", refs, result)
				}
				_, _, _, err = tx.deviceReport(j.Mission, j.Task, "Use observed data.", "activation")
				if name == "observation" && err != nil || name != "observation" && !errors.Is(err, ErrInvalid) {
					t.Fatal("choice ignored the final request", err)
				}
				return nil
			})
		})
	}
}
