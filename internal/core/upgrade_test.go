package core

import (
	"os"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
)

// Early developer databases could have a lower public counter than the
// ordinals backfilled on historical events. No customer data is used here.
func TestLegacyPublicCursorRepair(t *testing.T) {
	s := database(t)
	ctx := t.Context()
	p, q := seed(t, s), seed(t, s)
	var before []Event
	for _, owner := range []Principal{p, q} {
		mustWrite(t, s, owner, func(tx *Tx) error {
			tx.Event("", "first", "public")
			tx.record(Event{Private: true, Kind: "private", Detail: "restricted"})
			tx.Event("", "second", "public")
			if owner == p {
				before = tx.Events("", 0, 10)
				tx.exec("UPDATE ensemble.workspaces SET public_cursor=0")
			}
			return tx.failure
		})
	}
	admin, err := pgx.Connect(ctx, os.Getenv("ENSEMBLE_ADMIN_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)
	repair, err := migrations.ReadFile("migrations/013_public_cursor.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err = pgx.BeginFunc(ctx, admin, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(5830101)"); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, string(repair))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, owner := range []Principal{p, q} {
		mustWrite(t, s, owner, func(tx *Tx) error {
			if owner == p && !reflect.DeepEqual(before, tx.Events("", 0, 10)) {
				t.Fatal("historical events changed")
			}
			tx.Event("", "third", "public")
			var n int64
			if !tx.read("SELECT public_seq FROM ensemble.events WHERE data->>'kind'='third'", &n) || n != 3 {
				t.Fatal("ordinal mismatch", n, tx.failure)
			}
			return tx.failure
		})
		member := Principal{Scope: owner.Scope, User: "sam"}
		if err := s.View(ctx, member, func(tx *Tx) error {
			events := tx.Events("", 0, 10)
			if len(events) != 3 || tx.Head() != 3 || events[1].Kind != "second" || events[2].Seq != 3 {
				t.Fatal("incorrect public projection", events, tx.Head())
			}
			return tx.failure
		}); err != nil {
			t.Fatal(err)
		}
	}
}
