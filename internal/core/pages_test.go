package core

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/eoisa/isa-harness/internal/project"
	"github.com/jackc/pgx/v5"
)

func readAll[T any](t *testing.T, want, max int, get func(string) (Page[T], error), key func(T) string) []T {
	t.Helper()
	var out []T
	seen := map[string]bool{}
	for after := ""; ; {
		p, err := get(after)
		if err != nil || p.Revision != 1 || len(p.Items) > max {
			t.Fatal(err, p.Revision, len(p.Items))
		}
		for _, x := range p.Items {
			id := key(x)
			if id == "" || seen[id] {
				t.Fatalf("invalid or duplicate page item %q", id)
			}
			seen[id] = true
			out = append(out, x)
		}
		if p.Next == "" {
			break
		}
		if len(p.Items) != max || key(p.Items[len(p.Items)-1]) != p.Next {
			t.Fatal("invalid marker", p.Next)
		}
		after = p.Next
	}
	if len(out) != want {
		t.Fatalf("retrieved %d rows, want %d", len(out), want)
	}
	return out
}

func TestMissionPages(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := makeMission(t, s, p, Micro, false)
	other := makeMission(t, s, p, Micro, false)
	var existing int
	mustWrite(t, s, p, func(tx *Tx) error {
		m, err := tx.Mission(id)
		if err != nil {
			return err
		}
		existing = len(tx.messages(id))
		root := tx.tasks(id)[0]
		for i := range 132 {
			x := Task{ID: fmt.Sprintf("task_%03d", i), Mission: id, Revision: 1, Parent: root.ID, Created: tx.Now, History: []string{"private input"}, Role: "analyst", State: "accepted"}
			if i%2 == 0 {
				x.State = "ready"
			}
			tx.putTask(&x)
			e := Expense{ID: ID("charge"), Task: x.ID, Account: "private account", State: "settled", Mission: id, At: tx.Now}
			e.Attempt = e.ID
			if i%3 == 0 {
				e.State = "unknown"
			}
			tx.save("expenses", e.ID, e, id)
			tx.say(m, "lead", "progress", x.ID)
			if i < 35 {
				a := Artifact{ID: ID("file"), Mission: id, Task: x.ID, Revision: 1, Kind: "patch", Created: tx.Now, Edits: []project.Edit{{Path: "excluded"}}}
				tx.save("artifacts", a.ID, a, id)
			}
		}
		return tx.failure
	})
	if err := s.View(t.Context(), p, func(tx *Tx) error {
		d, err := tx.Detail(id)
		if err != nil {
			return err
		}
		m := d.Mission
		if d.Counts != (Counts{Total: 133, Ready: 67, Accepted: 66}) {
			t.Fatal(d.Counts)
		}
		for _, c := range []string{"tasks", "expenses", "artifacts", "messages"} {
			if d.Next[c] == "" {
				t.Fatal("missing next", c)
			}
		}
		tasks := readAll(t, 133, PageSize, func(a string) (Page[Task], error) { return tx.Tasks(m, a, "") }, func(x Task) string { return x.ID })
		ready := readAll(t, 67, PageSize, func(a string) (Page[Task], error) { return tx.Tasks(m, a, "ready") }, func(x Task) string { return x.ID })
		for _, v := range tasks {
			if v.History != nil {
				t.Fatal("history exposed")
			}
		}
		for _, v := range ready {
			if v.State != "ready" {
				t.Fatal("filter ignored")
			}
		}
		if _, err := tx.Tasks(m, "", "hidden"); !errors.Is(err, ErrInvalid) {
			t.Fatal(err)
		}
		charges := readAll(t, 132, PageSize, func(a string) (Page[Expense], error) { return tx.Expenses(m, a) }, func(x Expense) string { return x.ID })
		for i, v := range charges {
			if (v.State == "unknown") != (i < 44) || v.Account != "" {
				t.Fatal("billing projection", i)
			}
		}
		arts := readAll(t, 35, EvidencePageSize, func(a string) (Page[Artifact], error) { return tx.Evidence(m, a) }, func(x Artifact) string { return x.ID })
		for _, v := range arts {
			if v.Edits != nil {
				t.Fatal("edit exposed")
			}
		}
		a, err := tx.ArtifactFor(m, arts[34].ID)
		if err != nil || !reflect.DeepEqual(a, arts[34]) {
			t.Fatal("bad citation", a, err)
		}
		messages := readAll(t, existing+132, PageSize, func(a string) (Page[Message], error) { return tx.Conversation(m, a) }, func(x Message) string { return x.ID })
		slices.Reverse(d.Artifacts)
		if !reflect.DeepEqual(d.Tasks, tasks[:PageSize]) || !reflect.DeepEqual(d.Expenses, charges[:PageSize]) || !reflect.DeepEqual(d.Artifacts, arts[:EvidencePageSize]) ||
			d.Next["tasks"] != tasks[PageSize-1].ID || d.Next["messages"] != messages[PageSize-1].ID || d.Next["expenses"] != charges[PageSize-1].ID || d.Next["artifacts"] != arts[EvidencePageSize-1].ID {
			t.Fatal("batched first pages diverged from cursor reads")
		}
		slices.Reverse(d.Messages)
		if !reflect.DeepEqual(d.Messages, messages[:PageSize]) {
			t.Fatal("message order")
		}
		different, err := tx.Mission(other)
		if err != nil {
			return err
		}
		hidden := m
		hidden.Withheld = 1
		masked, err := tx.firstMissionPages(hidden)
		if err != nil || masked.Counts != (Counts{}) || masked.Tasks == nil || masked.Artifacts == nil || masked.Messages == nil || len(masked.Tasks)+len(masked.Artifacts)+len(masked.Messages) > 0 ||
			masked.Next["tasks"] != "" || masked.Next["artifacts"] != "" || masked.Next["messages"] != "" || !reflect.DeepEqual(masked.Expenses, d.Expenses) {
			t.Fatal("batched view of withdrawn work", err)
		}
		for _, wrong := range []Mission{different, hidden} {
			if _, err := tx.Tasks(wrong, d.Next["tasks"], ""); !errors.Is(err, ErrMissing) {
				t.Fatal("task marker", err)
			}
			if _, err := tx.Evidence(wrong, d.Next["artifacts"]); !errors.Is(err, ErrMissing) {
				t.Fatal("artifact marker", err)
			}
			if _, err := tx.ArtifactFor(wrong, arts[34].ID); !errors.Is(err, ErrMissing) {
				t.Fatal("citation", err)
			}
			if _, err := tx.Conversation(wrong, d.Next["messages"]); !errors.Is(err, ErrMissing) {
				t.Fatal("message marker", err)
			}
		}
		if _, err := tx.Expenses(different, d.Next["expenses"]); !errors.Is(err, ErrMissing) {
			t.Fatal("charge marker", err)
		}
		return tx.failure
	}); err != nil {
		t.Fatal(err)
	}
}

func TestAuditTailAndPublicActivity(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	id := makeMission(t, s, p, Micro, false)
	mustWrite(t, s, p, func(tx *Tx) error {
		for i := range 8 {
			tx.record(Event{Actor: "alex", Private: true, Kind: "private.inspected", Detail: "admin only"})
			tx.record(Event{Actor: "zoe", Private: true, Kind: "private.inspected", Detail: "reviewer only"})
			tx.batchEvents(id, []Event{{Kind: "first", Mission: id, Detail: "hidden"}, {Kind: "second", Mission: id, Detail: "hidden"}})
			if i == 4 {
				m, err := tx.Mission(id)
				if err != nil {
					return err
				}
				m.WithheldSeq = tx.Head()
				tx.putMission(&m)
			}
		}
		return tx.failure
	})
	for _, user := range []string{"alex", "zoe", "sam"} {
		if err := s.View(t.Context(), Principal{p.Scope, user}, func(tx *Tx) error {
			seq := tx.Events("", 0, 500)
			tail := tx.LatestEvents(9)
			if tx.Actor.Security() {
				if !reflect.DeepEqual(tail, seq[len(seq)-9:]) {
					t.Fatalf("wrong audit tail for %s", user)
				}
			} else if len(tail) != 0 {
				t.Fatal("audit exposed")
			}
			d, err := tx.Detail(id)
			if err != nil {
				return err
			}
			if d.Mission.WithheldSeq != 0 || len(d.Events) < 16 {
				t.Fatal(d)
			}
			for i, e := range d.Events {
				if e.Private || e.Seq != int64(i+1) || (e.Detail == "Withheld") != (i < len(d.Events)-6) {
					t.Fatal("public sequence or redaction", user, i, e)
				}
			}
			return tx.failure
		}); err != nil {
			t.Fatal(err)
		}
	}
}

type detailProbe struct {
	pgx.Tx
	sizes     []int
	breakLast bool
}

func (p *detailProbe) SendBatch(ctx context.Context, b *pgx.Batch) pgx.BatchResults {
	p.sizes = append(p.sizes, b.Len())
	if p.breakLast {
		// Fail after earlier rows could have been read. The caller must
		// discard the entire detail and propagate the error.
		b.Queue("SELECT 1 / $1::integer", 0)
	}
	return p.Tx.SendBatch(ctx, b)
}

func TestFirstMissionBatch(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	other := seed(t, s)
	id := makeMission(t, s, p, Micro, false)
	if err := s.View(t.Context(), other, func(tx *Tx) error {
		probe := &detailProbe{Tx: tx.db}
		tx.db = probe
		if _, err := tx.Detail(id); !errors.Is(err, ErrMissing) || len(probe.sizes) != 0 {
			t.Fatal("unresolved mission reached batch")
		}
		return tx.failure
	}); err != nil {
		t.Fatal(err)
	}
	for _, fail := range []bool{false, true} {
		err := s.View(t.Context(), p, func(tx *Tx) error {
			probe := &detailProbe{Tx: tx.db, breakLast: fail}
			tx.db = probe
			got, err := tx.Detail(id)
			if !slices.Equal(probe.sizes, []int{8}) {
				t.Fatal("unexpected batch", probe.sizes)
			}
			if fail {
				if err == nil || tx.failure == nil || !reflect.DeepEqual(got, Detail{}) {
					t.Fatal("partial result after batch error")
				}
				return err
			}
			if err != nil || got.Mission.ID != id || got.Counts.Total != 1 || len(got.Tasks) != 1 {
				t.Fatal("missing detail", err)
			}
			return tx.failure
		})
		if (err != nil) != fail {
			t.Fatal("unexpected transaction result", err)
		}
	}
}
