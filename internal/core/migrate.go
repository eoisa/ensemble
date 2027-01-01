package core

import (
	"context"
	"embed"
	"fmt"

	"github.com/jackc/pgx/v5"
)

//go:embed migrations/*.sql
var migrations embed.FS

type migration struct {
	name, digest, sql string
}

// Disk order is fixed by the embedded directory. Only an exact prefix can
// upgrade safely. Reject an unknown future version or an internal gap before
// executing any migration.
func remaining(all, applied []migration) ([]migration, error) {
	for i, row := range applied {
		if i >= len(all) || row.name != all[i].name {
			return nil, fmt.Errorf("unexpected migration %s at position %d", row.name, i+1)
		}
		if row.digest != all[i].digest {
			return nil, fmt.Errorf("applied migration %s changed", row.name)
		}
	}
	return all[len(applied):], nil
}

func pending(ctx context.Context, tx pgx.Tx, all []migration) ([]migration, error) {
	rows, err := tx.Query(ctx, `SELECT name,digest FROM ensemble.migrations ORDER BY name COLLATE "C"`)
	if err != nil {
		return nil, err
	}
	history, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (migration, error) {
		var m migration
		err := row.Scan(&m.name, &m.digest)
		return m, err
	})
	if err != nil {
		return nil, err
	}
	return remaining(all, history)
}

func migrationSet() ([]migration, error) {
	files, err := migrations.ReadDir("migrations")
	if err != nil {
		return nil, err
	}
	var all []migration
	for _, file := range files {
		contents, err := migrations.ReadFile("migrations/" + file.Name())
		if err != nil {
			return nil, err
		}
		all = append(all, migration{file.Name(), Digest(contents), string(contents)})
	}
	return all, nil
}

func Migrate(ctx context.Context, url string) error {
	all, err := migrationSet()
	if err != nil {
		return err
	}
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	// A current deployment needs only a shared lock. Even a queued
	// exclusive lock would hold up every subsequent API and worker call.
	// READ COMMITTED supplies a fresh snapshot after acquiring each lock.
	var current bool
	err = pgx.BeginTxFunc(ctx, conn, pgx.TxOptions{IsoLevel: pgx.ReadCommitted, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock_shared(5830101)"); err != nil {
			return err
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT pg_catalog.to_regclass('ensemble.migrations') IS NOT NULL`).Scan(&exists); err != nil || !exists {
			return err
		}
		left, err := pending(ctx, tx, all)
		if err != nil || len(left) > 0 {
			return err
		}
		current = true
		return verifyBoundaries(ctx, tx)
	})
	if err != nil || current {
		return err
	}
	// Never upgrade a held shared lock. A concurrent migrator may have
	// committed in the gap, so reread and validate the entire manifest.
	return pgx.BeginTxFunc(ctx, conn, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(5830101)"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `CREATE SCHEMA IF NOT EXISTS ensemble;
    CREATE TABLE IF NOT EXISTS ensemble.migrations (name text PRIMARY KEY, digest text NOT NULL, applied timestamptz NOT NULL DEFAULT now())`); err != nil {
			return err
		}
		left, err := pending(ctx, tx, all)
		if err != nil {
			return err
		}
		for _, m := range left {
			if _, err := tx.Exec(ctx, m.sql); err != nil {
				return fmt.Errorf("applying %s: %w", m.name, err)
			}
			if _, err := tx.Exec(ctx, "INSERT INTO ensemble.migrations(name,digest) VALUES ($1,$2)", m.name, m.digest); err != nil {
				return err
			}
		}
		return verifyBoundaries(ctx, tx)
	})
}
