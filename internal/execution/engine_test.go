package execution

import (
	"errors"
	"os"
	"testing"

	"github.com/eoisa/isa-harness/internal/core"
)

func start(t *testing.T) (*Engine, core.Principal, string) {
	t.Helper()
	if testing.Short() || os.Getenv("ISA_DATABASE_URL") == "" {
		t.Skip("use make test")
	}
	s, err := core.Open(t.Context(), os.Getenv("ISA_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Pool.Close)
	p := core.Principal{Scope: core.Scope{Tenant: core.ID("org"), Space: "home"}, User: "owner"}
	if err = s.Provision(t.Context(), p.Scope, core.Workspace{ID: "home", Name: "Acme", Budget: 5_000_000, MaxWorkers: 32}, []core.Member{{ID: p.User, Name: "Owner", Role: "admin"}}); err != nil {
		t.Fatal(err)
	}
	var r core.Receipt
	if err = s.Write(t.Context(), p, func(tx *core.Tx) error {
		r, err = tx.Create(core.NewMission{Goal: "Make onboarding better."})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return &Engine{Store: s}, p, r.ID
}
func TestOnboarding(t *testing.T) {
	e, p, id := start(t)
	var n int
	for ; n < 40; n++ {
		err := e.Step(t.Context(), p.Scope)
		if errors.Is(err, core.ErrIdle) {
			break
		}
		if err != nil {
			t.Fatal(n, err)
		}
	}
	err := e.Store.View(t.Context(), p, func(tx *core.Tx) error {
		d, err := tx.Detail(id)
		if err != nil {
			return err
		}
		if d.Mission.State != "delivered" || len(d.Tasks) != 8 || len(d.Effects) != 4 || d.Mission.Held != 0 {
			t.Fatalf("steps %d: %+v tasks %d effects %d", n, d.Mission, len(d.Tasks), len(d.Effects))
		}
		for _, task := range d.Tasks {
			if task.State != "accepted" {
				t.Fatal(task)
			}
		}
		for _, effect := range d.Effects {
			if effect.State != "confirmed" || effect.Head == "" {
				t.Fatal(effect)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
func TestAmbiguousPublication(t *testing.T) {
	e, p, id := start(t)
	for i := 0; i < 30; i++ {
		j, err := e.Store.Claim(t.Context(), p.Scope, LocalPricing)
		if errors.Is(err, core.ErrIdle) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if err = e.turn(t.Context(), j); err != nil {
			t.Fatal(err)
		}
	}
	d, err := e.Store.NextEffect(t.Context(), p.Scope)
	if err != nil {
		t.Fatal(id, err)
	}
	if _, err = e.Store.NextEffect(t.Context(), p.Scope); !errors.Is(err, core.ErrIdle) {
		t.Fatal("duplicate send", err)
	}
	if err = e.Store.Confirm(t.Context(), d, core.Result{Unknown: true}); err != nil {
		t.Fatal(err)
	}
	if _, err = e.Store.NextEffect(t.Context(), p.Scope); !errors.Is(err, core.ErrIdle) {
		t.Fatal("unconfirmed send repeated", err)
	}
}

func TestAgentForumAcrossMissions(t *testing.T) {
	e, p, initial := start(t)
	var id string
	if err := e.Store.Write(t.Context(), p, func(tx *core.Tx) error {
		if _, err := tx.CommandMission(initial, core.Control{Action: "stop"}); err != nil {
			return err
		}
		r, err := tx.Create(core.NewMission{Goal: "Make onboarding better", Forum: true})
		id = r.ID
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 30; i++ {
		err := e.Step(t.Context(), p.Scope)
		if errors.Is(err, core.ErrIdle) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	var first, second, postID string
	err := e.Store.Write(t.Context(), p, func(tx *core.Tx) error {
		d, err := tx.Detail(id)
		if err != nil {
			return err
		}
		if d.Mission.State != "delivered" || len(d.Mission.Context) < 2 {
			t.Fatalf("missing team exchange: %+v", d.Mission)
		}
		board, err := tx.Board("", "")
		if err != nil {
			return err
		}
		if len(board) != 1 || len(board[0].Posts) != 2 {
			t.Fatal(board)
		}
		posts := board[0].Posts
		if posts[0].Attempt == posts[1].Attempt || posts[1].Intent != "challenge" || posts[0].Label == "" {
			t.Fatal(posts)
		}
		postID = posts[0].ID
		r, err := tx.Create(core.NewMission{Goal: "Inventory files", Forum: true})
		if err != nil {
			return err
		}
		first = r.ID
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	j, err := e.Store.Claim(t.Context(), p.Scope, LocalPricing)
	if err != nil || j.Mission.ID != first || len(j.Posts) != 0 {
		t.Fatal("unreviewed cross-mission release", err, j.Posts)
	}
	if err = e.Store.Write(t.Context(), p, func(tx *core.Tx) error {
		if _, err := tx.CommandMission(first, core.Control{Action: "stop"}); err != nil {
			return err
		}
		if _, err := tx.Promote(postID, "Aggregate checked for release"); err != nil {
			return err
		}
		r, err := tx.Create(core.NewMission{Goal: "Inventory files", Forum: true})
		second = r.ID
		return err
	}); err != nil {
		t.Fatal(err)
	}
	j, err = e.Store.Claim(t.Context(), p.Scope, LocalPricing)
	if err != nil || len(j.Posts) != 1 {
		t.Fatal("release lost", err, j.Posts)
	}
	if err = e.Store.Write(t.Context(), p, func(tx *core.Tx) error {
		if _, err := tx.Hold(postID, "source withdrawn"); err != nil {
			return err
		}
		d, err := tx.Detail(second)
		if err != nil {
			return err
		}
		if d.Mission.State != "paused" || len(d.Tasks) != 0 {
			t.Fatal("exposed context visible after withdrawal")
		}
		prior, err := tx.Detail(id)
		if err != nil {
			return err
		}
		if len(prior.Artifacts) != 0 || len(prior.Messages) != 0 {
			t.Fatal("withdrawn results persisted in projection")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
