package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/jackc/pgx/v5"

	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/strictjson"
)

func restore(ctx context.Context, s *core.Store, deployments []core.Deployment, args []string) error {
	if err := verifyRestoreTarget(ctx, s, deployments); err != nil {
		return err
	}
	if args[0] == "recover" {
		for _, d := range deployments {
			if err := s.QuarantineRestore(ctx, d.Scope, args[1]); err != nil {
				return fmt.Errorf("%s/%s: %w", d.Tenant, d.Space, err)
			}
			fmt.Printf("Quarantined %s/%s.\n", d.Tenant, d.Space)
		}
		return nil
	}
	file, err := os.Open(args[1])
	if err != nil {
		return err
	}
	defer file.Close()
	var reviewFile struct {
		Reviews []core.RestoreReview `json:"reviews"`
	}
	if err := strictjson.Decode(file, &reviewFile, 1<<20); err != nil {
		return err
	}
	unique := map[core.Scope]core.RestoreReview{}
	for _, row := range reviewFile.Reviews {
		if !row.Valid() || unique[row.Scope].Case != "" {
			return core.ErrInvalid
		}
		unique[row.Scope] = row
	}
	if len(unique) != len(deployments) {
		return core.ErrInvalid
	}
	for _, d := range deployments {
		if _, ok := unique[d.Scope]; !ok {
			return core.ErrInvalid
		}
	}
	for _, d := range deployments {
		if err := s.ClearRestore(ctx, d, unique[d.Scope]); err != nil {
			return fmt.Errorf("%s/%s: %w", d.Tenant, d.Space, err)
		}
		fmt.Printf("Recorded review for %s/%s. Admission remains frozen.\n", d.Tenant, d.Space)
	}
	return nil
}

// An offline restore requires an exact inventory. A partial member file or a
// runtime connection to another database must not silently leave a tenant live.
func verifyRestoreTarget(ctx context.Context, s *core.Store, deployments []core.Deployment) error {
	admin, err := pgx.Connect(ctx, os.Getenv("ENSEMBLE_ADMIN_URL"))
	if err != nil {
		return err
	}
	defer admin.Close(ctx)
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	probe := core.ID("offline")
	var pid int
	if err := tx.QueryRow(ctx, "SELECT pg_backend_pid() FROM set_config('application_name',$1,true)", probe).Scan(&pid); err != nil {
		return err
	}
	var same, offline bool
	if err := admin.QueryRow(ctx, `SELECT
    EXISTS(SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND pid=$1 AND application_name=$2),
    NOT EXISTS(SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND pid<>$1 AND application_name='ensemble')`, pid, probe).Scan(&same, &offline); err != nil {
		return err
	}
	if !same || !offline {
		return errors.New("stop all Ensemble processes and point both connections to the same isolated restore database")
	}
	// Fail if the operator role cannot see the complete inventory.
	if _, err := admin.Exec(ctx, "SET row_security=off"); err != nil {
		return err
	}
	rows, err := admin.Query(ctx, "SELECT tenant,space FROM ensemble.workspaces")
	if err != nil {
		return err
	}
	defer rows.Close()
	inventory := map[core.Scope]bool{}
	for rows.Next() {
		var scope core.Scope
		if err := rows.Scan(&scope.Tenant, &scope.Space); err != nil {
			return err
		}
		inventory[scope] = true
	}
	if rows.Err() != nil {
		return rows.Err()
	}
	for _, d := range deployments {
		if !inventory[d.Scope] {
			return errors.New("configured workspace missing from the restored database")
		}
		delete(inventory, d.Scope)
	}
	if len(inventory) != 0 {
		return errors.New("recovery requires the full workspace inventory")
	}
	return nil
}
