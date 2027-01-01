package core

import (
	"context"
	"os"
	"testing"
	"time"
)

// A replica checking a current schema cannot wait for the writer to finish.
// Otherwise an exclusive migrator can also strand unrelated read transactions
// behind itself while a long-lived writer waits for their results.
func TestMigrationCurrentWithWriter(t *testing.T) {
	s := database(t)
	p := seed(t, s)
	err := s.Write(t.Context(), p, func(*Tx) error {
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		return Migrate(ctx, os.Getenv("ENSEMBLE_ADMIN_URL"))
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestMigrationOrder(t *testing.T) {
	a, b, c := migration{"a", "x", ""}, migration{"b", "y", ""}, migration{"c", "z", ""}
	all := []migration{a, b, c}
	for length := range 4 {
		left, err := remaining(all, all[:length])
		if err != nil || len(left) != 3-length || len(left) > 0 && left[0] != all[length] {
			t.Fatal(length, "valid history rejected", err, left)
		}
	}
	for _, bad := range [][]migration{{a, c}, {b, c}, {a, {name: "b", digest: "stale"}}, {a, b, c, {name: "d"}}} {
		if _, err := remaining(all, bad); err == nil {
			t.Error("accepted invalid history", bad)
		}
	}
}
