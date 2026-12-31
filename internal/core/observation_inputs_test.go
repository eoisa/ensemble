package core

import (
	"testing"

	"github.com/eoisa/isa-harness/internal/fixture"
)

func TestObservationReceipts(t *testing.T) {
	job := func() (Job, Exposure, ModelRequest) {
		snapshot := fixture.Source()
		a := Artifact{ID: "first", Mission: "m", Task: "research", Author: "attempt", Revision: 2, Kind: "baseline", Paths: []string{fixture.File}, Body: fixture.Observe(snapshot, fixture.File), Title: "Measured baseline · " + fixture.File}
		j := Job{Mission: Mission{ID: "m", Revision: 2, Mode: Local, LocalModel: DeviceModel, Snapshot: snapshot.ID}, Task: Task{Role: "lead", Grant: Grant{Read: true}, Provider: "local/" + DeviceModel}, Snapshot: snapshot, Artifacts: []Artifact{a}}
		observed, ok := j.ObservationIn(a.Title, a.Body)
		if !ok {
			t.Fatal("valid observation not recognized")
		}
		return j, Exposure{Artifacts: []string{a.ID}}, ModelRequest{Bytes: len(a.Body), Digest: Digest([]byte("request")), Forum: []PostRange{}, Observations: []ObservationInput{observed}}
	}
	j, e, r := job()
	if !r.valid(j, e) {
		t.Fatal("no approval")
	}
	for i, change := range []func(*Job, *Exposure, *ModelRequest){
		func(j *Job, _ *Exposure, _ *ModelRequest) { j.Artifacts[0].Revision++ },
		func(j *Job, _ *Exposure, _ *ModelRequest) { j.Artifacts[0].Mission = "different" },
		func(j *Job, _ *Exposure, _ *ModelRequest) { j.Artifacts[0].Kind = "finding" },
		func(j *Job, _ *Exposure, _ *ModelRequest) { j.Task.Role = "coordinator" },
		func(j *Job, _ *Exposure, _ *ModelRequest) { j.Task.Grant.Read = false },
		func(j *Job, _ *Exposure, _ *ModelRequest) { j.Snapshot.Files[fixture.File] += "\n" },
		func(_ *Job, e *Exposure, _ *ModelRequest) { e.Artifacts = []string{"wrong"} },
		func(_ *Job, _ *Exposure, r *ModelRequest) { r.Bytes-- },
		func(_ *Job, _ *Exposure, r *ModelRequest) { r.Observations[0].Bytes-- },
		func(_ *Job, _ *Exposure, r *ModelRequest) { r.Observations[0].Digest = Digest(nil) },
		func(_ *Job, e *Exposure, r *ModelRequest) {
			e.Artifacts = append(e.Artifacts, "second")
			r.Observations = append(r.Observations, r.Observations[0])
		},
		func(j *Job, _ *Exposure, r *ModelRequest) {
			// A matching title and digest cannot turn fabricated fixture
			// results into a measured observation.
			j.Artifacts[0].Body = "All checks passed"
			r.Observations[0].Bytes = len(j.Artifacts[0].Body)
			r.Observations[0].Digest = Digest([]byte(j.Artifacts[0].Body))
		},
	} {
		j, e, r := job()
		change(&j, &e, &r)
		if r.valid(j, e) {
			t.Fatalf("invalid receipt %d accepted", i)
		}
	}
}
