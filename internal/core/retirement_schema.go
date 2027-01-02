package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Reviewed child-before-parent order. Keep posts ahead of threads because
// count_posts_delete updates the latter. Never discover new delete targets.
var retirementTables = strings.Fields(`
 workflow_slots workflows forum_samples forum_positions tool_inclusions corpus_grades model_requests model_starts observations
 post_consumers post_links releases objections incident_blocks incidents posts reviews threads
 live_leases recall_pages recalled_work recalls
 expenses exposures decisions effects artifacts task_counts tasks messages owner_attention missions
 corpus_jobs snapshots outbox events receipts
 login_challenges terminals sessions members
 account_load account_seconds provider_pauses provider_keys provider_accounts
 worker_checkins pool_logins workspaces`)

var (
	errRetirementSchema  = errors.New("retirement inventory requires a reviewed database schema")
	errRetirementOffline = errors.New("stop all other clients and use the isolated database owner")
)

func retirementLock(ctx context.Context, tx pgx.Tx, scope Scope) error {
	if _, err := tx.Exec(ctx, `SET LOCAL search_path=pg_catalog,pg_temp;
 SET LOCAL TIME ZONE 'UTC'; SET LOCAL datestyle='ISO, YMD'; SET LOCAL intervalstyle='iso_8601';
 SET LOCAL extra_float_digits=3; SET LOCAL bytea_output='hex'; SET LOCAL row_security=on;
 SET LOCAL lock_timeout='2s'; SET LOCAL statement_timeout='5min'`); err != nil {
		return err
	}
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT current_user=session_user AND pg_get_userbyid(relowner)=session_user
    AND NOT pg_is_in_recovery() AND current_setting('session_replication_role')='origin'
    AND pg_try_advisory_xact_lock(5830101)
    FROM pg_class WHERE oid='ensemble.migrations'::regclass`).Scan(&ok); err != nil || !ok {
		return errRetirementOffline
	}
	if err := retirementOffline(ctx, tx); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "SELECT set_config('ensemble.tenant',$1,true),set_config('ensemble.space',$2,true)", scope.Tenant, scope.Space); err != nil {
		return err
	}
	// Require an explicit outage for the one database. These are names
	// compiled into the binary. Never build this list from a user or catalog.
	names := []string{"migrations", "retired_ids"}
	names = append(names, retirementTables...)
	if _, err := tx.Exec(ctx, "LOCK TABLE ensemble."+strings.Join(names, ",ensemble.")+" IN ACCESS EXCLUSIVE MODE NOWAIT"); err != nil {
		return errRetirementOffline
	}
	all, err := migrationSet()
	if err != nil {
		return err
	}
	left, err := pending(ctx, tx, all)
	if err != nil || len(left) != 0 {
		return errRetirementSchema
	}
	if err = verifyBoundaries(ctx, tx); err != nil {
		return err
	}
	// No unreviewed persistent collections, delete rules or side effects.
	// Also refuse an incoming foreign key from an unreviewed schema.
	err = tx.QueryRow(ctx, `WITH tables AS (
   SELECT oid,relname,relkind,relowner FROM pg_class
   WHERE relnamespace='ensemble'::regnamespace AND relkind IN ('r','p','m','f')
 )
 SELECT (SELECT count(*)=cardinality($1::text[]) AND count(DISTINCT relname)=cardinality($1)
   AND bool_and(relkind='r' AND relname=ANY($1) AND pg_get_userbyid(relowner)=session_user) FROM tables)
   AND NOT EXISTS(SELECT FROM pg_inherits WHERE inhparent IN(SELECT oid FROM tables) OR inhrelid IN(SELECT oid FROM tables))
   AND NOT EXISTS(SELECT FROM pg_rewrite WHERE ev_class IN(SELECT oid FROM tables))
   AND NOT EXISTS(SELECT FROM pg_constraint WHERE contype='f' AND confrelid IN(SELECT oid FROM tables)
     AND (conrelid NOT IN(SELECT oid FROM tables)
       OR (confdeltype NOT IN ('a','r') AND NOT (confdeltype='c' AND conrelid='ensemble.live_leases'::regclass AND confrelid='ensemble.tasks'::regclass))))
   AND NOT EXISTS(SELECT FROM pg_trigger WHERE NOT tgisinternal AND tgrelid IN(SELECT oid FROM tables)
     AND (tgtype & 8)<>0 AND NOT (tgrelid='ensemble.posts'::regclass AND tgname='count_posts_delete'
       AND tgfoid='ensemble.count_posts()'::regprocedure AND tgtype=8 AND tgenabled IN ('O','A')))`, names).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return errRetirementSchema
	}
	return nil
}

func retirementOffline(ctx context.Context, tx pgx.Tx) error {
	var ok bool
	err := tx.QueryRow(ctx, `SELECT pg_stat_clear_snapshot()`).Scan(new(any))
	if err != nil {
		return err
	}
	err = tx.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM pg_stat_activity WHERE datname=current_database() AND pid<>pg_backend_pid()
  AND (backend_type IS NULL OR backend_type NOT IN ('autovacuum worker','parallel worker')))
  AND NOT EXISTS(SELECT FROM pg_prepared_xacts WHERE database=current_database())`).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return errRetirementOffline
	}
	return nil
}

type RetirementCollection struct {
	Table  string `json:"table"`
	Rows   int64  `json:"rows"`
	Digest string `json:"digest"`
}

func retirementInventory(ctx context.Context, tx pgx.Tx, s Scope) ([]RetirementCollection, int64, error) {
	var counts []RetirementCollection
	var total int64
	for _, table := range retirementTables {
		// Stream fixed-size row fingerprints in a stable order. No row bytes or
		// individual row digests leave the inspection process in its receipt.
		rows, err := tx.Query(ctx, `SELECT sha256(convert_to(to_jsonb(d)::text,'UTF8')) FROM ONLY ensemble.`+table+` AS d
    WHERE tenant=$1 AND space=$2 ORDER BY 1`, s.Tenant, s.Space)
		if err != nil {
			return nil, 0, err
		}
		h := sha256.New()
		var count int64
		for rows.Next() {
			var hash []byte
			if err = rows.Scan(&hash); err != nil {
				rows.Close()
				return nil, 0, err
			}
			if len(hash) != sha256.Size {
				rows.Close()
				return nil, 0, errRetirementSchema
			}
			h.Write(hash)
			count++
		}
		if err = rows.Err(); err != nil {
			return nil, 0, err
		}
		counts = append(counts, RetirementCollection{table, count, hex.EncodeToString(h.Sum(nil))})
		total += count
	}
	return counts, total, nil
}
