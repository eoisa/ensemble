package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"github.com/eoisa/isa-harness/internal/project"
	"github.com/eoisa/isa-harness/internal/workset"
	"strings"
	"sync"
	"testing"
)

func testDeliveryCases(t *testing.T, sub project.Submission, tag string) *workset.Prepared {
	t.Helper()
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	err := enc.Encode(workset.Definition{Snapshot: sub.Snapshot, Path: sub.Checks.Path, Function: sub.Checks.Function, Provenance: tag, Authorized: true, Jobs: 2, Cases: 4})
	if err != nil {
		t.Fatal(err)
	}
	b.WriteString(`{"cases":[{"args":[0,7000],"expect":"continue"},{"args":[7000,7000],"expect":"fleet-only-marker"}]}` + "\n")
	b.WriteString(`{"cases":[{"args":[8000,8000],"expect":"ready"},{"args":[8001,8000],"expect":"invalid"}]}` + "\n")
	set, err := workset.Parse(&b)
	if err != nil {
		t.Fatal(err)
	}
	return set
}

func TestDeliveryTrial(t *testing.T) {
	s, p, q, base, id := protectedFunctionDelivery(t)
	ctx := t.Context()
	checker := Digest([]byte("checker"))
	var parent PatchExport
	var view TrialSource
	err := s.View(ctx, p, func(tx *Tx) error {
		var err error
		parent, err = tx.SelectedPatch(id)
		if err != nil {
			return err
		}
		if _, err := tx.TrialSource(id, parent.Pin(), strings.Repeat("a", 64)); !errors.Is(err, ErrDenied) {
			t.Fatal(err)
		}
		if _, err := tx.TrialSource(id, strings.Repeat("a", 64), checker); !errors.Is(err, ErrConflict) {
			t.Fatal(err)
		}
		view, err = tx.TrialSource(id, parent.Pin(), checker)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, stranger := range []Principal{q, {p.Scope, "sam"}, {p.Scope, "zoe"}} {
		err = s.View(ctx, stranger, func(tx *Tx) error {
			_, err := tx.TrialSource(id, parent.Pin(), checker)
			return err
		})
		if !errors.Is(err, ErrDenied) && !errors.Is(err, ErrMissing) {
			t.Fatalf("unrelated actor reached the patch: %v", err)
		}
	}
	template := testDeliveryCases(t, base, "Extra cases")
	next, err := template.Substitute(view.next)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = view.Prepare(template, template.Manifest().Digest); !errors.Is(err, ErrConflict) {
		t.Fatal("accepted the original program", err)
	}
	trial, err := view.Prepare(template, next.Manifest().Digest)
	if err != nil {
		t.Fatal(err)
	}
	if trial.link != parent.Delivery(template.Manifest().Digest) {
		t.Fatal("wrong link")
	}
	settings := NewMission{Mode: Evaluation, Binding: "test-profile", Evaluator: checker}
	key := ID("test")
	launch := func(set PreparedTrial, n NewMission) (Receipt, error) {
		var result Receipt
		err := s.Write(ctx, p, func(tx *Tx) error {
			var err error
			result, err = tx.StartTrial(key, "delivery-checks", set, n)
			return err
		})
		return result, err
	}
	count := func(want int) {
		t.Helper()
		err := s.View(ctx, p, func(tx *Tx) error {
			var n int
			if !tx.read("SELECT count(*) FROM isa.snapshots WHERE data ? 'deliveryPin'", &n) || n != want || len(tx.Sources()) != 2 || len(tx.Missions()) != 1+want {
				t.Fatalf("orphaned or reusable source: %d %v", n, tx.failure)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	bad := settings
	bad.Binding = ""
	if _, err := launch(trial, bad); err == nil {
		t.Fatal("accepted invalid dispatch configuration")
	}
	count(0)
	var wg sync.WaitGroup
	var results [3]Receipt
	var errs [3]error
	for i := range results {
		wg.Go(func() { results[i], errs[i] = launch(trial, settings) })
	}
	wg.Wait()
	for i, r := range results {
		if errs[i] != nil || r.ID == "" || r != results[0] {
			t.Fatalf("duplicate launches: %v %v", results, errs)
		}
	}
	count(1)
	second := testDeliveryCases(t, base, "Replacement cases")
	changed, err := second.Substitute(view.next)
	if err != nil {
		t.Fatal(err)
	}
	other, err := view.Prepare(second, changed.Manifest().Digest)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := launch(other, settings); !errors.Is(err, ErrConflict) {
		t.Fatal("reused key for a new template", err)
	}
	source := inspect(t, s, p, id)
	if len(source.DeliveryChecks) != 1 || source.DeliveryChecks[0].ID != results[0].ID ||
		source.DeliveryChecks[0].Template != template.Manifest().Digest ||
		source.DeliveryChecks[0].Manifest != next.Manifest().Digest || source.DeliveryChecks[0].Tally != nil {
		t.Fatal("missing or premature summary", source.DeliveryChecks)
	}
	child := inspect(t, s, p, results[0].ID)
	m := child.Mission
	if m.Verifies == nil || *m.Verifies != trial.link || m.Corpus == nil || m.Corpus.Manifest != next.Manifest() || m.Publish || m.Forum || m.LocalModel != "" || m.Mode != Evaluation || m.Revision != 1 {
		t.Fatal("incorrect derived authority", m)
	}
	data, _ := json.Marshal(child)
	if bytes.Contains(data, []byte("fleet-only-marker")) || bytes.Contains(data, []byte("withheld-expected-response")) {
		t.Fatal("expected answer escaped to detail")
	}
	mustWrite(t, s, p, func(tx *Tx) error {
		clone := settings
		clone.Snapshot = m.Snapshot
		clone.Goal = "Try to reuse a replacement"
		if _, err := tx.Create(clone); !errors.Is(err, ErrDenied) {
			t.Fatal("derived source was reusable", err)
		}
		if !tx.deliveryCurrent(m) {
			t.Fatal("missing parent grant")
		}
		h := *m.Verifies
		h.Verdict = ID("artifact")
		altered := m
		altered.Verifies = &h
		if tx.deliveryCurrent(altered) {
			t.Fatal("different verdict retained authority")
		}
		return nil
	})
	evaluationLead(t, s, p, "partition")
	jobs, out := evaluationWorkers(t, s, p, 2)
	for _, j := range jobs {
		if j.Snapshot.Files[base.Checks.Path] != view.next.Files[base.Checks.Path] {
			t.Fatal("workers did not receive delivered program")
		}
	}
	// Model a parent hold during the checks, before either worker returns.
	mustWrite(t, s, p, func(tx *Tx) error {
		old, err := tx.Mission(id)
		if err != nil {
			return err
		}
		old.Withheld = old.Revision
		tx.putMission(&old)
		return nil
	})
	if x := inspect(t, s, p, id).DeliveryChecks; len(x) != 0 {
		t.Fatal("parent hold left results visible", x)
	}
	if _, err := launch(trial, settings); !errors.Is(err, ErrConflict) {
		t.Fatal("issued cached receipt after parent withdrawal", err)
	}
	if _, err := s.CheckIn(ctx, jobs); !errors.Is(err, ErrStale) {
		t.Fatal("renewed held delivery", err)
	}
	if err := s.CompleteGrades(ctx, jobs, out); !errors.Is(err, ErrStale) {
		t.Fatal("accepted held grades", err)
	}
	count(1)
}

func TestDeliveryMatrixConfirmation(t *testing.T) {
	s, p, _, base, id := protectedFunctionDelivery(t)
	ctx := t.Context()
	checker := Digest([]byte("checker"))
	var view TrialSource
	if err := s.View(ctx, p, func(tx *Tx) error {
		parent, err := tx.SelectedPatch(id)
		if err != nil {
			return err
		}
		view, err = tx.TrialSource(id, parent.Pin(), checker)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// This fixture verifies dispatch authority only. It never credits a
	// grade or assumes the return value matches the Boolean rule.
	args := func(x, y int64) []project.Scalar { return []project.Scalar{{Value: x}, {Value: y}} }
	d := workset.Definition{Snapshot: base.Snapshot, Path: base.Checks.Path, Function: base.Checks.Function, Provenance: "test comparisons", Authorized: true, Jobs: 2, Cases: 16,
		Matrix: &workset.Matrix{Axes: []workset.Axis{{Name: "done", Range: []int64{101, 104}}, {Name: "total", Range: []int64{101, 104}}},
			AnyOf: [][]workset.Condition{{{Left: "done", Op: "eq", Right: "total"}}}, Allow: args(102, 102), Deny: args(102, 103), JobSeconds: 10, Retries: 1}}
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	template, err := workset.Parse(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	next, err := template.Substitute(view.next)
	if err != nil {
		t.Fatal(err)
	}
	trial, err := view.Prepare(template, next.Manifest().Digest)
	if err != nil {
		t.Fatal(err)
	}
	actual := NewMission{Mode: Evaluation, Binding: "test-profile", Evaluator: checker, MatrixID: template.Manifest().Digest,
		MatrixLimits: workset.MatrixLimits{Cases: 16, JobSeconds: 10, WorkerSeconds: 30}}
	key := ID("test")
	start := func(settings NewMission) (Receipt, error) {
		var receipt Receipt
		err := s.Write(ctx, p, func(tx *Tx) error {
			var err error
			receipt, err = tx.StartTrial(key, "delivery-checks", trial, settings)
			return err
		})
		return receipt, err
	}
	checkDenied := func() {
		t.Helper()
		for _, change := range []func(*NewMission){
			func(n *NewMission) { n.MatrixID = "" },
			func(n *NewMission) { n.MatrixID = next.Manifest().Digest },
			func(n *NewMission) { n.MatrixID = next.Manifest().Matrix },
			func(n *NewMission) { n.MatrixLimits.Cases-- },
			func(n *NewMission) { n.MatrixLimits.WorkerSeconds-- },
			func(n *NewMission) { n.MatrixLimits.JobSeconds-- },
		} {
			n := actual
			change(&n)
			if _, err := start(n); !errors.Is(err, ErrDenied) {
				t.Fatal("unconfirmed or over limit", err)
			}
		}
	}
	checkDenied()
	if len(inspect(t, s, p, id).DeliveryChecks) != 0 {
		t.Fatal("unconfirmed matrix started")
	}
	ok, err := start(actual)
	if err != nil {
		t.Fatal(err)
	}
	checkDenied()
	if again, err := start(actual); err != nil || again.ID != ok.ID {
		t.Fatal("retry", err)
	}
	child := inspect(t, s, p, ok.ID).Mission
	if child.Verifies == nil || *child.Verifies != trial.link || child.Corpus == nil || child.Corpus.Manifest != next.Manifest() || child.Publish || child.Forum || child.LocalModel != "" || child.Mode != Evaluation || len(inspect(t, s, p, id).DeliveryChecks) != 1 {
		t.Fatal("incorrect matrix delivery link or authority")
	}
}
