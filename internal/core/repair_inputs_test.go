package core

import (
	"testing"

	"github.com/eoisa/isa-harness/internal/project"
)

func TestRepairInputRequiresCompleteStatement(t *testing.T) {
	const code = "function count(n, d) {\n  return Math.round(n / d);\n}\n"
	const proposal = "return Math.ceil(n / d);"
	const path = "src/count.js"
	job := func() (Job, Exposure, ModelRequest) {
		s := project.Snapshot{ID: "set", Files: map[string]string{path: code}}
		j := Job{Snapshot: s, Mission: Mission{Snapshot: s.ID, Mode: Local, LocalModel: DeviceModel, Deliverable: "change",
			Checks: &project.CheckInfo{Count: 6, Path: path, Function: "count"}},
			Task: Task{Role: "builder", Turn: 2, Provider: "local/" + DeviceModel, Grant: Grant{Read: true, Edit: true}}}
		read := ReadReceipt{Kind: "read", Path: path, Turn: 1, Size: len(code), Bytes: len(code), Digest: Digest([]byte(code))}
		e := Exposure{Reads: []ReadReceipt{read}}
		r := ModelRequest{Bytes: len(code) + len(proposal), Digest: Digest([]byte("request")), Forum: []PostRange{},
			Files:   []FileRange{{Turn: 1, Bytes: len(code), Digest: read.Digest}},
			Repairs: []RepairInput{{Path: path, Line: 2, Bytes: len(proposal), Digest: Digest([]byte(proposal))}}}
		return j, e, r
	}
	j, e, r := job()
	if !r.valid(j, e) {
		t.Fatal("missing authorization")
	}
	for i, change := range []func(*Job, *Exposure, *ModelRequest){
		func(j *Job, _ *Exposure, _ *ModelRequest) { j.Task.Grant.Read = false },
		func(j *Job, _ *Exposure, _ *ModelRequest) { j.Task.Grant.Edit = false },
		func(j *Job, _ *Exposure, _ *ModelRequest) { j.Task.Grant.Target = "src/elsewhere.js" },
		func(j *Job, _ *Exposure, _ *ModelRequest) { j.Task.Role = "lead" },
		func(j *Job, _ *Exposure, _ *ModelRequest) { j.Mission.Publish = true },
		func(j *Job, _ *Exposure, _ *ModelRequest) { j.Mission.Deliverable = "report" },
		func(j *Job, _ *Exposure, _ *ModelRequest) { j.Mission.Checks = nil },
		func(j *Job, _ *Exposure, _ *ModelRequest) {
			j.Mission.Mode = Connected
			j.Task.Provider = "openai/model"
		},
		func(_ *Job, e *Exposure, _ *ModelRequest) { e.Reads = nil },
		func(_ *Job, _ *Exposure, r *ModelRequest) { r.Bytes-- },
		func(_ *Job, _ *Exposure, r *ModelRequest) { r.Repairs = append(r.Repairs, r.Repairs[0]); r.Bytes *= 2 },
		func(_ *Job, _ *Exposure, r *ModelRequest) { r.Repairs[0].Line = 1 },
		func(_ *Job, _ *Exposure, r *ModelRequest) { r.Repairs[0].Line = 0 },
		func(_ *Job, _ *Exposure, r *ModelRequest) { r.Repairs[0].Line = 10 },
		func(_ *Job, _ *Exposure, r *ModelRequest) { r.Repairs[0].Path = "other.js" },
		func(_ *Job, _ *Exposure, r *ModelRequest) { r.Repairs[0].Digest = "invented" },
		func(_ *Job, _ *Exposure, r *ModelRequest) { r.Repairs[0].Bytes = 0 },
		func(_ *Job, _ *Exposure, r *ModelRequest) { r.Repairs[0].Bytes = 721; r.Bytes = 1000 },
		func(_ *Job, _ *Exposure, r *ModelRequest) { r.Files = nil },
		func(_ *Job, _ *Exposure, r *ModelRequest) {
			r.Files[0].Bytes = 35
			r.Files[0].Digest = Digest([]byte(code[:35]))
		},
	} {
		j, e, r = job()
		change(&j, &e, &r)
		if r.valid(j, e) {
			t.Fatal("accepted invalid statement menu", i)
		}
	}
}
