package providers

import (
	"bytes"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/core"
)

func retryJob() core.Job {
	j := failedCalculation()
	const code = "function size(count, batch) {\n  return count % batch;\n}\n"
	path := j.Mission.Checks.Path
	j.Snapshot.Files[path] = code
	j.Snapshot.Brief = "Find the next boundary from each start."
	j.Artifacts = nil
	j.Task.Failures = 2
	supplyRead(&j, path, code)
	return j
}

func TestShortRepairRequest(t *testing.T) {
	j := retryJob()
	j.Task.Grant.Forum = true
	j.Task.ObservedFirst = true
	j.Posts = []core.Post{{ID: "old", Text: "This is a peer theory."}}
	j.Task.History = append(j.Task.History, "There is a second-hand diagnosis.")
	j.Artifacts = []core.Artifact{{ID: "theory", Kind: "finding", Body: "This is an unverified suggestion."}}
	body, menu, err := devicePrompt(j)
	if err != nil || len(menu) != 1 || !allowedAction(menu, `{"kind":"patch","text":"Repair the boundary.","path":"src/size.js","line":2,"replacement":"return batch;"}`) {
		t.Fatal("unavailable patch", err)
	}
	for _, s := range []string{"The last submission", j.Snapshot.Brief, "count % batch", "src/size.js", "Preserve existing"} {
		if !bytes.Contains(body, []byte(s)) {
			t.Fatal("missing", s)
		}
	}
	for _, s := range []string{"peer theory", "second-hand", "unverified suggestion"} {
		if bytes.Contains(body, []byte(s)) {
			t.Fatal("unexpected", s)
		}
	}
	if !approveBody(j, body, func(req *core.ModelRequest) error {
		if len(req.Files) != 1 || len(req.Repairs) > 0 || len(req.Forum) > 0 {
			t.Fatal("wrong context receipt", req)
		}
		return nil
	}) {
		t.Fatal("failed to record input")
	}
	if allowedAction(menu, `{"kind":"patch","text":"test","path":"src/size.js","line":3,"replacement":"return batch;"}`) {
		t.Fatal("broadened permitted lines")
	}
}

func TestShortRepairDoesNotExpandRights(t *testing.T) {
	for i, modify := range []func(*core.Job){
		func(j *core.Job) { j.Task.Failures = 0 },
		func(j *core.Job) { j.Task.Failures = 1 },
		func(j *core.Job) { j.Task.Failures = 3 },
		func(j *core.Job) { j.Mission.Publish = true },
		func(j *core.Job) { j.Task.Grant.Read = false },
		func(j *core.Job) { j.Task.Grant.Edit = false },
		func(j *core.Job) { j.Task.Grant.Target = "src/other.js" },
		func(j *core.Job) { j.Task.History = nil },
		func(j *core.Job) { j.Mission.Mode = core.Connected },
		func(j *core.Job) { j.Task.Role = "lead" },
		func(j *core.Job) { j.Mission.RequireCheck = true },
		func(j *core.Job) { j.Snapshot.Files["src/size.js"] = strings.Repeat("x", 3201) },
		func(j *core.Job) { j.Snapshot.Files["src/size.js"] += " " },
	} {
		j := retryJob()
		modify(&j)
		if _, ok := retryRequest(j, nil, nil); ok {
			t.Fatalf("invalid case %d", i)
		}
	}
}
