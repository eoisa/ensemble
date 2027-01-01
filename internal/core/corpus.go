package core

import (
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/eoisa/ensemble/internal/project"
	"github.com/eoisa/ensemble/internal/workset"
)

func (t *Tx) ImportCorpus(in *workset.Prepared) (Receipt, error) {
	return t.importCorpus(in, "")
}
func (t *Tx) importCorpus(in *workset.Prepared, pin string) (Receipt, error) {
	if !t.Actor.Admin() || t.Workspace.Frozen {
		return Receipt{}, ErrDenied
	}
	if in == nil || in.Manifest().Jobs < 1 {
		return Receipt{}, ErrInvalid
	}
	manifest := in.Manifest()
	source := in.Source()
	source.ID = ID("src")
	t.save("snapshots", source.ID, storedSource{DeliveryPin: pin, PathPolicy: project.PathPolicy, Snapshot: source, Corpus: &manifest, Matrix: in.Matrix()})
	if err := in.Batches(func(rows json.RawMessage) error {
		t.exec(`INSERT INTO ensemble.corpus_jobs(tenant,space,source,ordinal,digest,examples,data)
   SELECT $1,$2,$3,number,digest,count,data
   FROM jsonb_to_recordset($4::jsonb) AS j(number int,digest text,count int,data jsonb)`, t.Tenant, t.Space, source.ID, rows)
		return t.failure
	}); err != nil {
		return Receipt{}, err
	}
	t.record(Event{Kind: "corpus.registered", Subject: source.ID, Detail: fmt.Sprintf("%d jobs · %d examples · %s", manifest.Jobs, manifest.Cases, manifest.Digest)})
	return Receipt{ID: source.ID}, t.failure
}

// Plans are generated arithmetically by the controller. No model or worker
// proposes ranges, amounts, routes, participants or verdicts for these jobs.
const (
	PolicyChecker     = "local/cel-policy"
	CorpusChecker     = "local/wasi-evaluator"
	CorpusCoordinator = "local/evaluation-coordinator"
)

func sameValue[T comparable](a, b *T) bool { return a == b || a != nil && b != nil && *a == *b }

func (m Mission) CheckProvider() string {
	if m.Corpus != nil && m.Corpus.Engine == workset.PolicyEngine {
		return PolicyChecker
	}
	return CorpusChecker
}

func (m Mission) CorpusQuote(x Task) (Quote, error) {
	if m.ChoosingEvaluation() {
		if m.ChoosingOnAccount() || !m.validSelector(x) {
			return Quote{}, ErrDenied
		}
		return DeviceQuote(), nil
	}
	if m.Mode != Evaluation || m.Corpus == nil || x.Partition == nil || !x.Partition.Within(m.Corpus.Jobs) || x.Tally != nil ||
		m.Revision != 1 || m.LocalModel != "" || m.Forum || m.Publish || len(m.Context) != 0 || x.Grant.Forum || x.Grant.Read || x.Grant.Edit {
		return Quote{}, ErrDenied
	}
	if x.Role == "analyst" && x.Pack != nil && x.Pack.Number == x.Partition.First && x.Partition.Size() == 1 &&
		x.Grant.Verify && !x.Grant.Plan && !x.Divided && x.Parent != "" {
		return Quote{Provider: m.CheckProvider()}, nil
	}
	if (x.Role == "coordinator" && x.Parent != "" || x.Role == "lead" && x.Parent == "" && *x.Partition == (workset.Range{First: 1, Last: m.Corpus.Jobs})) &&
		x.Pack == nil && x.Grant.Plan && !x.Grant.Verify {
		return Quote{Provider: CorpusCoordinator}, nil
	}
	return Quote{}, ErrDenied
}

func (t *Tx) partition(m Mission, x *Task) error {
	ranges := x.Partition.Children()
	if len(ranges) == 0 || len(ranges) > 40 || x.Divided || x.Depth >= MaxDepth {
		return ErrConflict
	}
	var entries []workset.Entry
	if x.Partition.Size() <= 40 {
		entries = list[workset.Entry](t, `SELECT jsonb_build_object('number',ordinal,'count',examples,'digest',digest)
   FROM ensemble.corpus_jobs WHERE tenant=$1 AND space=$2 AND source=$3 AND ordinal BETWEEN $4 AND $5
   ORDER BY ordinal`, t.Tenant, t.Space, m.Snapshot, x.Partition.First, x.Partition.Last)
		if len(entries) != len(ranges) {
			return ErrConflict
		}
	}
	tasks := make([]Task, len(ranges))
	events := make([]Event, len(ranges))
	for i, r := range ranges {
		a := Assignment{Role: "coordinator", Name: fmt.Sprintf("Jobs %d–%d", r.First, r.Last), Goal: "Divide the assigned jobs and verify complete coverage."}
		if entries != nil {
			if entries[i].Number != r.First || r.Size() != 1 || !m.Corpus.Accepts(entries[i]) {
				return ErrConflict
			}
			a = Assignment{Role: "analyst", Name: fmt.Sprintf("Job %d", r.First), Goal: fmt.Sprintf("Evaluate %d examples in the protected checker.", entries[i].Count)}
		}
		task, err := t.assignment(m, *x, a)
		if err != nil {
			return err
		}
		task.Partition = &ranges[i]
		if entries != nil {
			task.Pack = &entries[i]
		}
		tasks[i] = task
		events[i] = Event{Mission: m.ID, Kind: "task.created", Detail: task.Name, Subject: task.ID, Actor: x.ID}
	}
	if c := m.EvaluationChoice; c != nil && x.Role == "lead" && c.Attempt == x.Attempt {
		if c.Selected <= 0 || c.Selected > len(c.Options) {
			return ErrDenied
		}
		p := c.Options[c.Selected-1]
		if m.Measurement != nil {
			t.record(Event{Mission: m.ID, Kind: "activity.chosen", Actor: x.Attempt, Subject: p.Source, Detail: m.Measurement.ID})
		}
		t.Event(m.ID, "evaluation.selected", fmt.Sprintf("Option %d · %s · %s", c.Selected, p.Source, p.Profile.Digest))
		t.say(m, "lead", "plan", fmt.Sprintf("I selected %s. %s", p.Name, c.Reason))
	}
	if err := t.insertTeam(m, tasks, events); err != nil {
		return err
	}
	x.State = "waiting"
	x.Divided = true
	x.ReadyAt = t.Now
	t.putTask(x)
	if x.Role == "lead" {
		t.say(m, "lead", "plan", fmt.Sprintf("I’ll run %d distinct jobs against %d protected examples. Each team will check its assigned range before I combine the results.", m.Corpus.Jobs, m.Corpus.Cases))
	}
	return t.failure
}

// A partition has at most 40 children. Read that parent in index order
// before sorting by range. Sorting the JSON directly on a cold plan can
// examine every assignment in the revision for each supervisor.
const corpusChildren = `SELECT child FROM ensemble.child_tasks($1,$2,$3,$4,1,41) AS s(child)
 ORDER BY ((child->'partition'->>'first')::int)`

// Bind the independent check to one immutable job key per grade.
// On a fresh import, before the planner has a sample, a flat join can
// scan a whole source per grade and compare ordinals only in a filter.
// OFFSET 0 keeps this correlated lookup inside the subquery.
const corpusProof = `SELECT jsonb_build_object('jobs',count(*),'passing',count(*) FILTER(WHERE g.data->>'passed'=g.data->>'count'),
    'cases',sum(j.examples),'passed',sum((g.data->>'passed')::int))
    FROM ensemble.corpus_grades g CROSS JOIN LATERAL (
     SELECT digest,examples FROM ensemble.corpus_jobs
     WHERE tenant=$1 AND space=$2 AND source=$4 AND ordinal=g.ordinal OFFSET 0
    ) AS j
    WHERE g.tenant=$1 AND g.space=$2 AND g.mission=$3 AND g.source=$4 AND g.data->>'digest'=j.digest
    AND (g.data->>'count')::int=j.examples AND g.data->>'checker'=$5`

// Recompute every parent summary from accepted children inside the same
// transaction. A leaf without a matching durable grade cannot contribute.
func (t *Tx) reduce(m Mission, x Task) (workset.Tally, error) {
	var sum workset.Tally
	expected := x.Partition.Children()
	children := list[Task](t, corpusChildren, t.Tenant, t.Space, m.ID, x.ID)
	if len(children) != len(expected) || len(children) == 0 {
		return sum, ErrConflict
	}
	for i, child := range children {
		r := expected[i]
		if child.State != "accepted" || child.Partition == nil || *child.Partition != r || child.Tally == nil || !child.Tally.Valid(r, m.Corpus.Manifest) ||
			(r.Size() == 1 && (child.Role != "analyst" || child.Pack == nil || child.Pack.Number != r.First || child.Pack.Count != child.Tally.Cases)) ||
			(r.Size() > 1 && (child.Role != "coordinator" || !child.Divided || child.Pack != nil)) {
			return sum, ErrConflict
		}
		sum.Add(*child.Tally)
	}
	if !sum.Valid(*x.Partition, m.Corpus.Manifest) {
		return sum, ErrConflict
	}
	if x.Role == "lead" {
		// The final independent rollup also catches a changed intermediate
		// summary, a missing proof or a mismatch with the registered job.
		var proof workset.Tally
		if !t.read(corpusProof, &proof, t.Tenant, t.Space, m.ID, m.Snapshot, m.Corpus.Checker) ||
			m.Tally == nil || *m.Tally != sum || sum != proof || sum.Jobs != m.Corpus.Jobs || sum.Cases != m.Corpus.Cases {
			return sum, ErrConflict
		}
	}
	return sum, t.failure
}

func (m Mission) acceptsEvaluation(x Task, out Outcome) bool {
	q, err := m.CorpusQuote(x)
	if err != nil || q.Provider != x.Provider || out.Charge != 0 || out.Failure != "" || out.Uncertain || out.Throttle != nil || out.Input != 0 || out.Output != 0 || out.Reference != "" ||
		out.Tool != nil || out.Observation != "" || out.Scores != nil || out.Verified || !out.Stream.Empty() || !out.Tests[1].Empty() || fingerprint(out.Action) != fingerprint(Action{Kind: out.Action.Kind}) {
		return false
	}
	if x.Pack != nil {
		return out.Action.Kind == "grade" && out.Grade != nil && out.Grade.Matches(*x.Pack, *m.Corpus) && !out.Tests[0].Empty()
	}
	return out.Grade == nil && out.Tests[0].Empty() && ((!x.Divided && out.Action.Kind == "partition") || (x.Divided && out.Action.Kind == "reduce"))
}

func gradeSummary(sum workset.Tally) string {
	return fmt.Sprintf("%d of %d examples passed.", sum.Passed, sum.Cases)
}
func (t *Tx) applyCorpus(m *Mission, x *Task, out Outcome) error {
	if m.ChoosingEvaluation() {
		return t.chooseEvaluation(m, x, out)
	}
	if !m.acceptsEvaluation(*x, out) {
		return ErrDenied
	}
	if x.Pack != nil {
		t.exec(`INSERT INTO ensemble.corpus_grades(tenant,space,mission,source,ordinal,task,attempt,data)
    VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, t.Tenant, t.Space, m.ID, m.Snapshot, x.Pack.Number, x.ID, x.Attempt, out.Grade)
		sum := out.Grade.Tally()
		x.Tally = &sum
		m.addGrade(sum)
		t.accept(*m, x, gradeSummary(sum))
		return t.failure
	}
	if !x.Divided {
		return t.partition(*m, x)
	}
	sum, err := t.reduce(*m, *x)
	if err != nil {
		return err
	}
	x.Tally = &sum
	text := fmt.Sprintf("%d of %d examples passed across %d distinct jobs. %d jobs had at least one mismatch.", sum.Passed, sum.Cases, sum.Jobs, sum.Jobs-sum.Passing)
	t.accept(*m, x, text)
	if x.Role == "lead" {
		m.Tally = &sum
		m.State = "delivered"
		m.Result = text
		report := t.artifact(*m, *x, Artifact{Kind: "report", Title: "Protected evaluation", Body: text + "\nCorpus " + m.Corpus.Digest + "\nChecker " + m.Corpus.Checker})
		t.say(*m, "lead", "result", text, report.ID)
		t.Event(m.ID, "mission.delivered", "All registered jobs accounted for")
	}
	return t.failure
}

// Only assigned leaf jobs carry program bytes and protected cases. A
// coordinator's input consists of its range and the public manifest.
func (t *Tx) corpusPacks(m Mission, src storedSource, selected []Task) (map[int]*project.FunctionChecks, error) {
	if m.Corpus == nil || src.Corpus == nil || *src.Corpus != m.Corpus.Manifest || src.Hash() != m.Corpus.Program {
		return nil, ErrDenied
	}
	wanted := map[int]workset.Entry{}
	numbers := make([]int, 0, len(selected))
	for _, task := range selected {
		if task.Pack == nil {
			continue
		}
		n := task.Pack.Number
		if _, ok := wanted[n]; ok {
			return nil, ErrDenied
		}
		wanted[n] = *task.Pack
		numbers = append(numbers, n)
	}
	if m.Corpus.Matrix != "" {
		// The immutable range is derived directly from the approved product and
		// job number. The final reduction joins the durable grade to that row.
		if _, err := src.Matrix.Compile(m.Corpus.Manifest); err != nil {
			return nil, ErrDenied
		}
		for _, entry := range wanted {
			if !m.Corpus.Accepts(entry) {
				return nil, ErrDenied
			}
		}
		return nil, nil
	}
	if src.Matrix != nil {
		return nil, ErrDenied
	}
	packs := map[int]*project.FunctionChecks{}
	if len(numbers) == 0 {
		return packs, nil
	}
	rows, err := t.db.Query(t.ctx, `SELECT n,(SELECT data FROM ensemble.corpus_jobs WHERE tenant=$1 AND space=$2 AND source=$3 AND ordinal=n)
  FROM unnest($4::int[]) AS b(n)`, t.Tenant, t.Space, m.Snapshot, numbers)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var n int
		var c project.FunctionChecks
		if err := rows.Scan(&n, &c); err != nil {
			return nil, err
		}
		e, ok := wanted[n]
		if !ok || c.Path != m.Corpus.Path || c.Function != m.Corpus.Function || (c.ObjectFields != nil) != m.Corpus.ObjectInput || len(c.Helpers) != m.Corpus.HelperCount || len(c.Cases) != e.Count || fingerprint(c) != e.Digest {
			return nil, ErrDenied
		}
		packs[n] = &c
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(packs) != len(numbers) {
		return nil, ErrConflict
	}
	return packs, nil
}

// Accumulate progress only when a protected grade is accepted. Final
// delivery still requires both independent rollups to agree with it.
func (m *Mission) addGrade(s workset.Tally) {
	if m.Tally == nil {
		m.Tally = &workset.Tally{}
	}
	m.Tally.Add(s)
}

type Mismatch struct {
	Task    string `json:"task"`
	Attempt string `json:"attempt"`
	workset.Grade
}
type Mismatches struct {
	Mission string     `json:"mission"`
	Items   []Mismatch `json:"items"`
	Next    string     `json:"next,omitempty"`
}

func (t *Tx) Mismatches(m Mission, after string) (Mismatches, error) {
	var res Mismatches
	if m.Mode != Evaluation || m.Corpus == nil || m.Withheld >= m.Revision || !t.sourcesClear(m) {
		return res, ErrMissing
	}
	if m.State != "delivered" || m.Tally == nil {
		return res, ErrConflict
	}
	start := 0
	if after != "" {
		n, err := strconv.Atoi(after)
		if err != nil || n < 1 || n > m.Corpus.Jobs || strconv.Itoa(n) != after {
			return res, ErrInvalid
		}
		start = n
	}
	const page = 24
	res.Mission = m.ID
	res.Items = list[Mismatch](t, `SELECT data||jsonb_build_object('task',task,'attempt',attempt)
 FROM ensemble.corpus_grades WHERE tenant=$1 AND space=$2 AND mission=$3 AND ordinal>$4
 AND (data->>'passed')::int < (data->>'count')::int ORDER BY ordinal LIMIT $5`, t.Tenant, t.Space, m.ID, start, page+1)
	if len(res.Items) > page {
		res.Items = res.Items[:page]
		res.Next = strconv.Itoa(res.Items[page-1].Number)
	}
	return res, t.failure
}
