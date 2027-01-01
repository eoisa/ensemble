package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/eoisa/ensemble/internal/capacity"
	"github.com/eoisa/ensemble/internal/workset"
)

func registerMatrix(t *testing.T, s *Store, p Principal) (string, *workset.Prepared) {
	t.Helper()
	return registerMatrixWindow(t, s, p, nil)
}

func registerMatrixWindow(t *testing.T, s *Store, p Principal, plan *capacity.Request) (string, *workset.Prepared) {
	t.Helper()
	f, err := os.Open("../../web/public/invitation-matrix.ndjson")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	set, err := workset.Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	src := registerCorpus(t, s, p, set)
	in := NewMission{Mode: Evaluation, Measurement: plan, Binding: "test-profile", Goal: "Evaluate every invitation", Evaluator: Digest([]byte("matrix checker")), Snapshot: src, MatrixID: set.Manifest().Digest, MatrixLimits: workset.MatrixLimits{Cases: 1536, JobSeconds: 30, WorkerSeconds: 150}}
	var id string
	mustWrite(t, s, p, func(tx *Tx) error {
		for i, change := range []func(*NewMission){
			func(m *NewMission) { m.MatrixID = "" },
			func(m *NewMission) { m.MatrixID = set.Manifest().Matrix },
			func(m *NewMission) { m.MatrixID = strings.Repeat("a", 64) },
			func(m *NewMission) { m.MatrixLimits.Cases-- },
			func(m *NewMission) { m.MatrixLimits.JobSeconds-- },
			func(m *NewMission) { m.MatrixLimits.WorkerSeconds-- },
			func(m *NewMission) { m.Mode = Local },
		} {
			bad := in
			change(&bad)
			if _, err := tx.Create(bad); !errors.Is(err, ErrInvalid) && !errors.Is(err, ErrDenied) {
				t.Fatalf("mutation %d: %v", i, err)
			}
		}
		result, err := tx.Create(in)
		id = result.ID
		return err
	})
	evaluationLead(t, s, p, "partition")
	return id, set
}

func TestMatrixGrading(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id, set := registerMatrix(t, s, p)
	jobs, err := s.ClaimBatch(t.Context(), p.Scope, evaluationPrice, 4)
	if err != nil || len(jobs) != 4 {
		t.Fatal(len(jobs), err)
	}
	for _, j := range jobs {
		if j.Matrix == nil || j.Checks != nil || j.Task.Pack == nil || !set.Manifest().Accepts(*j.Task.Pack) {
			t.Fatal("missing matrix")
		}
	}
	jobs[0].Matrix.Axes[2].Range[1]++
	if jobs[1].Matrix.Axes[2].Range[1] != 3 {
		t.Fatal("shared mutable table between workers")
	}
	if _, err = s.CheckIn(t.Context(), jobs); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	jobs[0].Matrix = set.Matrix()
	settle := func(jobs []Job) {
		t.Helper()
		stamp, err := s.CheckIn(t.Context(), jobs)
		if err != nil {
			t.Fatal(err)
		}
		var grades []Outcome
		for _, j := range jobs {
			e := *j.Task.Pack
			matched := 374
			if e.Number == 4 {
				matched = 384
			}
			out := Outcome{Clock: stamp, Action: Action{Kind: "grade"}, Grade: &workset.Grade{Entry: e, Checker: j.Mission.Corpus.Checker, Passed: matched}}
			for range e.Count {
				out.Tests[0].Output(time.Now())
			}
			grades = append(grades, out)
		}
		if err = s.CompleteGrades(t.Context(), jobs, grades); err != nil {
			t.Fatal(err)
		}
	}
	settle(jobs[:3])
	runCommand(t, s, p, id, Control{Action: "pause"})
	runCommand(t, s, p, id, Control{Action: "resume"})
	if _, err = s.CheckIn(t.Context(), jobs[3:]); !errors.Is(err, ErrStale) {
		t.Fatal("prior lease survived pause", err)
	}
	again, err := s.Claim(t.Context(), p.Scope, evaluationPrice)
	if err != nil || again.Mission.MatrixRetries != 1 || again.Task.Attempt == jobs[3].Task.Attempt || *again.Task.Pack != *jobs[3].Task.Pack {
		t.Fatal("lost retry accounting", err)
	}
	settle([]Job{again})
	evaluationLead(t, s, p, "reduce")
	d := inspect(t, s, p, id)
	want := workset.Tally{Jobs: 4, Passing: 1, Cases: 1536, Passed: 1506}
	if d.Mission.State != "delivered" || d.Mission.Tally == nil || *d.Mission.Tally != want || len(d.Effects) > 0 || d.Mission.MatrixRetries != 1 || d.Mission.Spent != 0 {
		t.Fatal(d.Mission)
	}
	raw, err := json.Marshal(d)
	if err != nil || bytes.Contains(raw, []byte("anyOf")) || bytes.Contains(raw, []byte("mayJoin(status")) {
		t.Fatal("protected data escaped")
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		page, err := tx.Intervals(d.Mission, "")
		if err != nil {
			return err
		}
		var b bytes.Buffer
		enc := json.NewEncoder(&b)
		enc.Encode(page.Window)
		for _, a := range page.Items {
			enc.Encode(a)
		}
		report, err := capacity.RecountAgainst(bytes.NewReader(b.Bytes()), false, set, "")
		if err != nil || report.Coverage == nil || !report.Coverage.Complete || report.Coverage.Finished != want {
			t.Fatal(report, err)
		}
		e, _ := set.Entry(2)
		changed := strings.Replace(b.String(), e.Digest, strings.Repeat("d", 64), 1)
		if changed == b.String() {
			t.Fatal("missing receipt")
		}
		if _, err := capacity.RecountAgainst(strings.NewReader(changed), false, nil, ""); err == nil {
			t.Fatal("accepted invalid range without supplied corpus")
		}
		return nil
	})
}

func TestMatrixRetriesAcrossPause(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id, _ := registerMatrix(t, s, p)
	jobs, err := s.ClaimBatch(t.Context(), p.Scope, evaluationPrice, 4)
	if err != nil || len(jobs) != 4 {
		t.Fatal(len(jobs), err)
	}
	runCommand(t, s, p, id, Control{Action: "pause"})
	runCommand(t, s, p, id, Control{Action: "resume"})
	if f := readForecast(t, s, p, id); f.Considered != 4 || f.Fits != 1 || f.RetryLimited != 3 {
		t.Fatal("forecast did not respect the one remaining retry", f)
	}
	next, err := s.ClaimBatch(t.Context(), p.Scope, evaluationPrice, 4)
	if err != nil || len(next) != 1 || next[0].Mission.MatrixRetries != 1 {
		t.Fatal(len(next), err)
	}
	if f := readForecast(t, s, p, id); f.Considered != 3 || f.Fits != 0 || f.RetryLimited != 3 {
		t.Fatal("forecast allowed retries after exhaustion", f)
	}
	if _, err = s.Claim(t.Context(), p.Scope, evaluationPrice); !errors.Is(err, ErrIdle) {
		t.Fatal(err)
	}
	if d := inspect(t, s, p, id); d.Mission.State != "running" {
		t.Fatal("live retry abandoned")
	}
	runCommand(t, s, p, id, Control{Action: "pause"})
	runCommand(t, s, p, id, Control{Action: "resume"})
	if _, err = s.Claim(t.Context(), p.Scope, evaluationPrice); !errors.Is(err, ErrIdle) {
		t.Fatal(err)
	}
	if d := inspect(t, s, p, id); d.Mission.State != "blocked" || d.Mission.MatrixRetries != 1 || d.Mission.Tally != nil {
		t.Fatal("exhausted allowance", d.Mission)
	}
}

func TestMatrixAtScale(t *testing.T) {
	if os.Getenv("ENSEMBLE_SCALE_TEST") != "yes" {
		t.Skip("make scale")
	}
	s := database(t)
	p := seed(t, s)
	data := `{"name":"Seat boundary","brief":"Verify requested seats.","files":{"access.js":"function fits(requested,available) {return requested<=available;}"},"path":"access.js","function":"fits","authorized":true,"provenance":"Synthetic seat limits for validating the scheduling bounds","jobs":35000,"cases":140000000000,"matrix":{"axes":[{"name":"requested","range":[0,349999]},{"name":"available","range":[1,400000]}],"anyOf":[[{"left":"requested","op":"le","right":"available"}]],"allow":[1,1],"deny":[2,1],"jobSeconds":3600,"retries":1000}}`
	set, err := workset.Parse(strings.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	id := registerCorpus(t, s, p, set)
	elapsed := time.Since(start)
	other := seed(t, s)
	mustWrite(t, s, other, func(tx *Tx) error {
		var n int
		if !tx.read("SELECT count(*) FROM ensemble.corpus_jobs WHERE source=$1", &n, id) || n != 0 {
			t.Fatal("cross-tenant visibility", n)
		}
		return nil
	})
	mustWrite(t, s, p, func(tx *Tx) error {
		var counts struct {
			Jobs         int
			Cases, Bytes int64
		}
		if !tx.read(`SELECT jsonb_build_object('jobs',count(*),'cases',sum(examples),'bytes',sum(pg_column_size(data)))
 FROM ensemble.corpus_jobs WHERE tenant=$1 AND space=$2 AND source=$3 AND (data->>'first')::bigint=(ordinal-1)::bigint*4000000
 AND (data->>'matrix')=$4`, &counts, p.Tenant, p.Space, id, set.Manifest().Matrix) || counts.Jobs != set.Manifest().Jobs || counts.Cases != int64(set.Manifest().Cases) || counts.Bytes > 16<<20 {
			t.Fatal("wrong schedule", counts, tx.failure)
		}
		t.Logf("Registered %d distinct ranges over %d inputs in %v, %d range bytes. No execution.", counts.Jobs, counts.Cases, elapsed, counts.Bytes)
		return nil
	})
}

func TestMatrixPartitionPressure(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	ctx := t.Context()
	data, err := os.ReadFile("../../web/public/invitation-matrix.ndjson")
	if err != nil {
		t.Fatal(err)
	}
	// Five coordinators precede the leaf work. Each partition can
	// insert 40 children. Exercise bulk claims through the real store.
	set, err := workset.Parse(strings.NewReader(strings.Replace(string(data), `"jobs":4`, `"jobs":200`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	src := registerCorpus(t, s, p, set)
	in := NewMission{Mode: Evaluation, Binding: "test-profile", Goal: "Evaluate every invitation", Evaluator: Digest([]byte("matrix checker")), Snapshot: src, MatrixID: set.Manifest().Digest, MatrixLimits: workset.MatrixLimits{Cases: 1536, JobSeconds: 30, WorkerSeconds: 201 * 30}}
	mustWrite(t, s, p, func(tx *Tx) error { _, err := tx.Create(in); return err })
	evaluationLead(t, s, p, "partition")
	var planners []Job
	for _, want := range []int{2, 2, 1} {
		batch, err := s.ClaimBatch(ctx, p.Scope, evaluationPrice, MaxBatch)
		if err != nil || len(batch) != want {
			t.Fatalf("got %d coordinators, want %d: %v", len(batch), want, err)
		}
		for _, j := range batch {
			if j.Task.Pack != nil || j.Task.Divided {
				t.Fatal("unexpected leaf or reduction")
			}
		}
		planners = append(planners, batch...)
	}
	if _, err = s.CheckIn(ctx, planners); err != nil {
		t.Fatal(err)
	}
	for _, j := range planners {
		complete(t, s, j, Action{Kind: "partition"}, 0)
	}
	leaves, err := s.ClaimBatch(ctx, p.Scope, evaluationPrice, MaxBatch)
	if err != nil || len(leaves) != 16 {
		t.Fatal("leaf concurrency was reduced", len(leaves), err)
	}
	for _, j := range leaves {
		if j.Task.Pack == nil {
			t.Fatal("missing leaf")
		}
	}
	id := leaves[0].Mission.ID
	approveWorkers(t, s, p, id, 100)
	approveWorkers(t, s, p, id, 200)
	for len(leaves) < MaxClockBatch+1 {
		batch, err := s.ClaimBatch(ctx, p.Scope, evaluationPrice, min(MaxBatch, MaxClockBatch+1-len(leaves)))
		if err != nil || len(batch) == 0 {
			t.Fatal("more leaf work", err)
		}
		leaves = append(leaves, batch...)
	}
	if err := s.RenewBatch(ctx, leaves); !errors.Is(err, ErrInvalid) {
		t.Fatal("wide clock limit", err)
	}
	group := leaves[:MaxClockBatch]
	if _, err := s.CheckIn(ctx, group); !errors.Is(err, ErrInvalid) {
		t.Fatal("preflight limit", err)
	}
	if err := s.RenewBatch(ctx, group); err != nil {
		t.Fatal(err)
	}
	last := group[len(group)-1]
	for _, breakRule := range []func(*Job){
		func(j *Job) { j.Reservation = 1 }, func(j *Job) { j.Request = &ModelRequest{} },
		func(j *Job) { j.Task.Pack = nil }, func(j *Job) { j.Matrix = nil }, func(j *Job) { j.Mission.Mode = Connected },
	} {
		changed := last
		breakRule(&changed)
		group[len(group)-1] = changed
		if err := s.RenewBatch(ctx, group); !errors.Is(err, ErrInvalid) {
			t.Fatal("mixed clock group", err)
		}
	}
	group[len(group)-1] = last
	group[len(group)-1].Task.Grant.Target = "unauthorized.js"
	if err := s.RenewBatch(ctx, group); !errors.Is(err, ErrStale) {
		t.Fatal("modified grant", err)
	}
	group[len(group)-1] = last
	if err := s.RenewBatch(ctx, group); err != nil {
		t.Fatal("valid repeat", err)
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		var parent Task
		if !tx.get("tasks", last.Task.Parent, &parent) || parent.State != "waiting" {
			t.Fatal("missing parent")
		}
		parent.Grant.Delegate = nil
		tx.putTask(&parent)
		return tx.failure
	})
	if err := s.RenewBatch(ctx, group); !errors.Is(err, ErrStale) {
		t.Fatal("withdrawn parent permission", err)
	}
}
