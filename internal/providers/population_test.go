package providers

import (
	"bytes"
	"testing"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
)

func TestPopulationRequiredAtDelivery(t *testing.T) {
	j := deviceJob()
	j.Mission.Deliverable = "report"
	j.Mission.Mode = core.Local
	j.Mission.LocalModel = core.DeviceModel
	j.Mission.Snapshot = "src_measured"
	j.Snapshot.ID = j.Mission.Snapshot
	j.Task = core.Task{Role: "lead", Grant: core.Grant{Plan: true, Read: true}}
	j.Children = []core.Task{{Role: "analyst", State: "accepted"}}
	j.Mission.Goal = "What should we measure? Use all rows."
	j.Artifacts = nil
	raw := project.Measurement{Name: "Combined", Group: "route", Successes: "activated", Trials: "eligible", CSV: "period,route,activated,eligible\na,search,3,4\nb,ads,1,2"}
	sub := raw
	sub.Name = "A slice"
	sub.Filter = &project.Filter{Column: "period", Equals: "a"}
	rates, err := (project.Submission{Snapshot: j.Snapshot, Measurements: []project.Measurement{raw, sub}}).Prepare()
	if err != nil {
		t.Fatal(err)
	}
	for i, b := range rates {
		j.Artifacts = append(j.Artifacts, core.Artifact{Title: b.Name, Author: "isa-system", Base: b.Digest, Body: b.Summary(), Baseline: &rates[i], Kind: "baseline", ID: b.Name})
	}
	payload, schema, err := devicePrompt(j)
	if err != nil || !bytes.Contains(payload, []byte("requiredPopulation")) || !allowedAction(schema, `{"kind":"deliver","measure":"rate_2"}`) ||
		allowedAction(schema, `{"kind":"deliver","measure":"rate_1"}`) || allowedAction(schema, `{"kind":"deliver","text":"Pick an arbitrary subset."}`) {
		t.Fatal("unlocked population", err)
	}
	j.Mission.Goal = "What should we measure?"
	payload, schema, err = devicePrompt(j)
	if err != nil || bytes.Contains(payload, []byte("requiredPopulation")) || !allowedAction(schema, `{"kind":"deliver","measure":"rate_1"}`) || !allowedAction(schema, `{"kind":"deliver","measure":"rate_2"}`) {
		t.Fatal("scope leaked into another request", err)
	}
}
