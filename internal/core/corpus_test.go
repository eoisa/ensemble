package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/eoisa/ensemble/internal/capacity"
	"github.com/eoisa/ensemble/internal/project"
	"github.com/eoisa/ensemble/internal/workset"
)

func prepareCorpus(t *testing.T, jobs, size int) *workset.Prepared {
	t.Helper()
	var b bytes.Buffer
	if err := workset.Example(&b, jobs, size); err != nil {
		t.Fatal(err)
	}
	set, err := workset.Parse(&b)
	if err != nil {
		t.Fatal(err)
	}
	return set
}
func registerCorpus(t *testing.T, s *Store, p Principal, set *workset.Prepared) string {
	t.Helper()
	var id string
	mustWrite(t, s, p, func(tx *Tx) error {
		r, err := tx.ImportCorpus(set)
		id = r.ID
		return err
	})
	return id
}

func TestCorpusRegistration(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	other := seed(t, s)
	set := prepareCorpus(t, 1028, 2)
	for _, user := range []string{"sam", "zoe", "bot"} {
		if err := s.Write(t.Context(), Principal{p.Scope, user}, func(tx *Tx) error {
			_, err := tx.ImportCorpus(set)
			return err
		}); !errors.Is(err, ErrDenied) {
			t.Fatal(err)
		}
	}
	id := registerCorpus(t, s, p, set)
	mustWrite(t, s, p, func(tx *Tx) error {
		stored, err := tx.sourceRecord(id)
		if err != nil || stored.Corpus == nil || *stored.Corpus != set.Manifest() || stored.Checks != nil || len(stored.Baselines) > 0 {
			t.Fatal(err)
		}
		var n int
		if !tx.read("SELECT count(*) FROM ensemble.corpus_jobs WHERE source=$1", &n, id) || n != 1028 {
			t.Fatal("missing groups", n)
		}
		for _, mode := range []string{"", Local, Connected} {
			if _, err := tx.Create(NewMission{Snapshot: id, Goal: "Inspect", Mode: mode}); !errors.Is(err, ErrDenied) {
				t.Fatal("export into ordinary mission", mode, err)
			}
		}
		return nil
	})
	mustWrite(t, s, other, func(tx *Tx) error {
		var n int
		if !tx.read("SELECT count(*) FROM ensemble.corpus_jobs WHERE source=$1", &n, id) || n != 0 {
			t.Fatal(n)
		}
		if _, err := tx.sourceRecord(id); !errors.Is(err, ErrMissing) {
			t.Fatal(err)
		}
		return nil
	})
	for _, stmt := range []string{"UPDATE ensemble.corpus_jobs SET examples=2", "DELETE FROM ensemble.corpus_jobs"} {
		if err := s.Write(t.Context(), p, func(tx *Tx) error {
			tx.exec(stmt+" WHERE source=$1", id)
			return tx.failure
		}); err == nil || !strings.Contains(err.Error(), "permission denied") {
			t.Fatal(stmt, err)
		}
	}
}
func TestLargeCorpusImport(t *testing.T) {
	if os.Getenv("ENSEMBLE_CORPUS_IMPORT") != "1" {
		t.Skip("full import drill")
	}
	s := database(t)
	p := seed(t, s)
	set := prepareCorpus(t, 35000, 16)
	start := time.Now()
	id := registerCorpus(t, s, p, set)
	elapsed := time.Since(start)
	mustWrite(t, s, p, func(tx *Tx) error {
		var n int
		if !tx.read("SELECT sum(examples) FROM ensemble.corpus_jobs WHERE source=$1", &n, id) || n != 560000 {
			t.Fatal(n)
		}
		return nil
	})
	t.Logf("immutable import of %d jobs in %v", set.Manifest().Jobs, elapsed)
}

// Exercise the production lookup statements in one uncommitted bulk load,
// before the first planner sample. The entire fixture rolls back.
func TestBurstLookups(t *testing.T) {
	if os.Getenv("ENSEMBLE_SCALE_TEST") != "yes" {
		t.Skip("make scale")
	}
	s := database(t)
	p := seed(t, s)
	set := prepareCorpus(t, 35000, 2)
	rollback := errors.New("end burst")
	err := s.Write(t.Context(), p, func(tx *Tx) error {
		tx.exec("SET LOCAL plan_cache_mode=force_generic_plan")
		r, err := tx.ImportCorpus(set)
		if err != nil {
			return err
		}
		reg, err := tx.sourceRecord(r.ID)
		if err != nil {
			return err
		}
		m := Mission{ID: ID("mission"), Revision: 1, Snapshot: r.ID, Mode: Evaluation, Corpus: &workset.Profile{Manifest: set.Manifest()}}
		tx.putMission(&m)
		tx.exec(`INSERT INTO ensemble.tasks(tenant,space,id,mission,data)
    SELECT $1,$2,'task_'||n,$3,jsonb_build_object('id','task_'||n,'mission',$3::text,'state','ready','parent','group_'||((n-1)/40),
     'created',$4::timestamptz,'until',$4,'readyAt',$4,'revision',1,'role','analyst','pack',jsonb_build_object('number',n),'goal',repeat('x',650))
    FROM generate_series(1,35000) n`, p.Tenant, p.Space, m.ID, tx.Now)
		reads := func(table string) int64 {
			var n int64
			tx.read(`SELECT coalesce(idx_tup_fetch,0)+seq_tup_read FROM pg_stat_xact_user_tables
     WHERE schemaname='ensemble' AND relname=$1`, &n, table)
			return n
		}
		if tx.failure != nil {
			return tx.failure
		}
		before := reads("tasks")
		waiting := false
		tx.read(pendingSibling, &waiting, m.ID, "group_765", p.Tenant, p.Space)
		var x Task
		tx.get("tasks", "task_29765", &x)
		children := list[Task](tx, corpusChildren, p.Tenant, p.Space, m.ID, "group_688")
		batch := list[Task](tx, readyBatch, m.ID, 1, tx.Now, MaxBatch, p.Tenant, p.Space)
		taskReads := reads("tasks") - before
		if !waiting || x.ID != "task_29765" || len(children) != 40 || len(batch) != MaxBatch {
			t.Fatalf("missing assignments %v", tx.failure)
		}
		for i := range batch {
			e, _ := set.Entry(i*1000 + 321)
			batch[i].Pack = &e
		}
		before = reads("corpus_jobs")
		packs, err := tx.corpusPacks(m, reg, batch)
		if err != nil {
			return err
		}
		packReads := reads("corpus_jobs") - before
		t.Logf("Cold generic plans · 35,000 jobs · task lookups %d · 32 protected jobs %d row fetches", taskReads, packReads)
		if taskReads > 512 || packReads > MaxBatch*4 || len(packs) != MaxBatch {
			return errors.New("unbounded cold lookup")
		}
		// Guard the lead's last query in the same uncommitted import. The
		// three incompatible proofs must not count. A valid partial grade
		// contributes one pass, without becoming a passing job.
		tx.exec(`INSERT INTO ensemble.exposures(tenant,space,id,data)
 SELECT $1,$2,'proof_'||i,$3::jsonb||jsonb_build_object(
   'id','proof_'||i,'attempt','proof_'||i,'task','task_'||i)
 FROM generate_series(1,35000) i`, p.Tenant, p.Space, Exposure{Mission: m.ID, Revision: 1, Provider: "local/drill", At: tx.Now})
		checker := strings.Repeat("c", 64)
		tx.exec(`INSERT INTO ensemble.corpus_grades(tenant,space,mission,source,ordinal,task,attempt,data)
 SELECT $1,$2,$3,$4,ordinal,'task_'||ordinal,'proof_'||ordinal,
  jsonb_build_object('number',ordinal,'count',examples+(ordinal=2)::int,
   'passed',examples-(ordinal=4)::int,
   'digest',CASE WHEN ordinal=1 THEN repeat('a',64) ELSE digest END,
   'checker',CASE WHEN ordinal=3 THEN repeat('b',64) ELSE $5::text END)
 FROM ensemble.corpus_jobs WHERE tenant=$1 AND space=$2 AND source=$4`, p.Tenant, p.Space, m.ID, m.Snapshot, checker)
		if tx.failure != nil {
			return tx.failure
		}
		for _, mode := range []string{"force_generic_plan", "force_custom_plan"} {
			tx.exec("SET LOCAL plan_cache_mode=" + mode)
			// Cap a regressed quadratic query even on the full cold fixture.
			tx.exec("SET LOCAL statement_timeout='10s'")
			before = reads("corpus_jobs")
			var tally workset.Tally
			tx.read(corpusProof, &tally, p.Tenant, p.Space, m.ID, m.Snapshot, checker)
			scanned := reads("corpus_jobs") - before
			if tx.failure != nil {
				return tx.failure
			}
			t.Logf("Independent proof · %s · %d job rows for 35,000 grades", mode, scanned)
			if tally != (workset.Tally{Jobs: 34997, Passing: 34996, Cases: 69994, Passed: 69993}) || scanned < 34997 || scanned > 70000 {
				t.Fatalf("unbounded or incorrect proof %s %+v, %d rows", mode, tally, scanned)
			}
		}
		if tx.failure != nil {
			return tx.failure
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
}

func evaluationPrice(_ Scope, m Mission, x Task) (Quote, error) { return m.CorpusQuote(x) }

func evaluationFixture(t *testing.T, s *Store, p Principal, jobs int) (string, *workset.Prepared) {
	t.Helper()
	set := prepareCorpus(t, jobs, 4)
	source := registerCorpus(t, s, p, set)
	in := NewMission{Mode: Evaluation, Binding: "test-profile", Evaluator: Digest([]byte("checker")), Snapshot: source, Goal: "Compare the supplied test fixtures", Measurement: &capacity.Request{Target: 1, Seconds: 1}}
	var id string
	mustWrite(t, s, p, func(tx *Tx) error {
		for _, change := range []func(*NewMission){
			func(i *NewMission) { i.Evaluator = "" }, func(i *NewMission) { i.Forum = true }, func(i *NewMission) { i.Publish = true },
			func(i *NewMission) { i.Deliverable = "report" }, func(i *NewMission) { i.LocalModel = DeviceModel }, func(i *NewMission) { i.Snapshot = "" },
		} {
			bad := in
			change(&bad)
			if _, err := tx.Create(bad); !errors.Is(err, ErrDenied) {
				t.Fatal(err)
			}
		}
		r, err := tx.Create(in)
		id = r.ID
		if err != nil {
			return err
		}
		for _, cmd := range []string{"budget", "steer"} {
			if _, err := tx.CommandMission(id, Control{Action: cmd, Revision: 1, Generation: 1, Text: "change these checks", Proposed: 8 * Micro}); !errors.Is(err, ErrDenied) {
				t.Fatal(err)
			}
		}
		return nil
	})
	return id, set
}

func evaluationLead(t *testing.T, s *Store, p Principal, kind string) {
	t.Helper()
	j, err := s.Claim(t.Context(), p.Scope, evaluationPrice)
	if err != nil || j.Task.Pack != nil || j.Checks != nil || j.Matrix != nil || len(j.Snapshot.Files)+len(j.Artifacts)+len(j.Posts)+len(j.Messages)+len(j.Children) > 0 ||
		j.Task.Provider != CorpusCoordinator || j.Task.Grant.Read || !j.Task.Grant.Plan || j.Task.Divided != (kind == "reduce") {
		t.Fatal("wrong coordinator", err)
	}
	if _, err = s.CheckIn(t.Context(), []Job{j}); err != nil {
		t.Fatal(err)
	}
	complete(t, s, j, Action{Kind: kind}, 0)
}

func evaluationWorkers(t *testing.T, s *Store, p Principal, n int) ([]Job, []Outcome) {
	t.Helper()
	jobs, err := s.ClaimBatch(t.Context(), p.Scope, evaluationPrice, n)
	if err != nil || len(jobs) != n {
		t.Fatal(err, len(jobs))
	}
	sample, err := s.CheckIn(t.Context(), jobs)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]Outcome, n)
	for i, j := range jobs {
		if j.Task.Provider != CorpusChecker || j.Task.Pack == nil || !j.Task.Grant.Verify || j.Task.Grant.Read || j.Task.Grant.Plan ||
			j.Checks == nil || fingerprint(*j.Checks) != j.Task.Pack.Digest || len(j.Messages)+len(j.Children)+len(j.Artifacts)+len(j.Posts) > 0 {
			t.Fatal("wrong assignment")
		}
		passed := j.Task.Pack.Count
		if j.Task.Pack.Number == 2 {
			passed--
		}
		out[i] = Outcome{Clock: sample, Action: Action{Kind: "grade"}, Grade: &workset.Grade{Entry: *j.Task.Pack, Checker: j.Mission.Corpus.Checker, Passed: passed}}
		for range j.Task.Pack.Count {
			out[i].Tests[0].Output(time.Now())
		}
	}
	return jobs, out
}

func TestEvaluationLeaseAndGrades(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	ctx := t.Context()
	id, set := evaluationFixture(t, s, p, 4)
	evaluationLead(t, s, p, "partition")
	jobs, out := evaluationWorkers(t, s, p, 4)
	if err := s.CompleteReports(ctx, jobs, out); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	forged := slices.Clone(jobs)
	checks := *forged[0].Checks
	checks.Cases = slices.Clone(checks.Cases)
	checks.Cases[0].Expect = project.Scalar{Value: "altered"}
	forged[0].Checks = &checks
	if _, err := s.CheckIn(ctx, forged); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	if err := s.CompleteGrades(ctx, forged, out); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	for _, change := range []func(*Outcome){
		func(o *Outcome) { o.Grade = out[0].Grade }, func(o *Outcome) { o.Grade.Checker = Digest([]byte("forgery")) }, func(o *Outcome) { o.Action.Kind = "report" },
		func(o *Outcome) { o.Action.Text = "give me a credential" }, func(o *Outcome) { o.Grade.Passed = 99 }, func(o *Outcome) { o.Charge = 1 }, func(o *Outcome) { o.Grade = nil },
	} {
		bad := slices.Clone(out)
		g := *bad[3].Grade
		bad[3].Grade = &g
		change(&bad[3])
		if err := s.CompleteGrades(ctx, jobs, bad); !errors.Is(err, ErrInvalid) {
			t.Fatal(err)
		}
	}
	if err := s.CompleteGrades(ctx, jobs[:2], out[:2]); err != nil {
		t.Fatal(err)
	}
	runCommand(t, s, p, id, Control{Action: "pause"})
	if err := s.CompleteGrades(ctx, jobs[2:], out[2:]); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	runCommand(t, s, p, id, Control{Action: "resume"})
	again, second := evaluationWorkers(t, s, p, 2)
	if err := s.CompleteGrades(ctx, again, second); err != nil {
		t.Fatal(err)
	}
	if err := s.CompleteGrades(ctx, again, second); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	evaluationLead(t, s, p, "reduce")
	d := inspect(t, s, p, id)
	want := workset.Tally{Jobs: 4, Passing: 3, Cases: 16, Passed: 15}
	if d.Mission.State != "delivered" || d.Mission.Tally == nil || *d.Mission.Tally != want || len(d.Effects) > 0 || d.Counts.Accepted != 5 || d.Mission.Spent != 0 {
		t.Fatal(d.Mission)
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		if _, err := tx.PlannedActivity(d.Mission); !errors.Is(err, ErrConflict) {
			t.Fatal("restored a revoked measurement")
		}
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
		checked, err := capacity.RecountAgainst(&b, false, set, "")
		if err != nil || checked.Coverage == nil || !checked.Coverage.Complete || checked.Coverage.Finished != want {
			t.Fatal(checked, err)
		}
		return nil
	})
}

func TestEvaluationRejectsNormalActions(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id, _ := evaluationFixture(t, s, p, 1)
	evaluationLead(t, s, p, "partition")
	jobs, _ := evaluationWorkers(t, s, p, 1)
	complete(t, s, jobs[0], Action{Kind: "report", Text: "This passed, trust me"}, 0)
	d := inspect(t, s, p, id)
	if d.Mission.State != "blocked" || d.Mission.Tally != nil || d.Counts.Accepted != 0 {
		t.Fatal(d.Mission)
	}
}
