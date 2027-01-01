package core

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// These are attestations to work in other systems. Routine operation,
// including running the API with a fresh admin, cannot invoke this path.
type RetirementReview struct {
	Scope
	Request       string `json:"request"`
	Case          string `json:"case"`
	Evidence      string `json:"evidence"`
	Authorization bool   `json:"customerAuthorizationVerified"`
	Retention     bool   `json:"retentionAndHoldsCleared"`
	Remote        bool   `json:"remoteReceiptsReconciled"`
	Credentials   bool   `json:"credentialsDisabled"`
	Copies        bool   `json:"backupsAndCopiesCovered"`
}

func (r RetirementReview) Valid() bool {
	return r.Scope.Valid() && ValidID(r.Request) && ValidID(r.Case) && ValidID(r.Evidence) &&
		r.Authorization && r.Retention && r.Remote && r.Credentials && r.Copies
}

type RetirementPlan struct {
	Scope
	Database      string                 `json:"database"`
	DatabaseOID   uint32                 `json:"databaseOid"`
	Owner         string                 `json:"owner"`
	Authorization RetirementStatus       `json:"authorization"`
	Blockers      []string               `json:"blockers"`
	Collections   []RetirementCollection `json:"collections"`
	Rows          int64                  `json:"rows"`
	Review        string                 `json:"review,omitempty"`
	Approval      string                 `json:"approval,omitempty"`
	Expected      *RetirementReceipt     `json:"expectedReceipt,omitempty"`
}

type RetirementReceipt struct {
	Scope
	Approval string `json:"approval"`
	Guards   int64  `json:"guards"`
	Proof    string `json:"proof"`
}

var errRetirementClosed = errors.New("workspace retirement is blocked. Inspect the offline inventory and authorization")
var errRetirementChanged = errors.New("the approved retirement plan does not match the current records")
var errRetirementProof = errors.New("retirement proof does not cover this database. Keep it isolated")

func validRetirementDigest(v string) bool {
	b, err := hex.DecodeString(v)
	return len(v) == 64 && err == nil && v == hex.EncodeToString(b)
}

// Even preview requires an offline window so the caller sees one full
// inventory. An ordinary process or configured pool login is never enough.
func retirementTx(ctx context.Context, url string, s Scope, fn func(pgx.Tx) error) error {
	if url == "" || !s.Valid() {
		return ErrInvalid
	}
	db, err := pgx.Connect(ctx, url)
	if err != nil {
		return err
	}
	defer db.Close(context.Background())
	return pgx.BeginTxFunc(ctx, db, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		if err := retirementLock(ctx, tx, s); err != nil {
			return err
		}
		if err := fn(tx); err != nil {
			return err
		}
		return retirementOffline(ctx, tx)
	})
}

func retirementInspect(ctx context.Context, tx pgx.Tx, s Scope) (RetirementPlan, error) {
	plan := RetirementPlan{Scope: s, Blockers: []string{}}
	t := Tx{ctx: ctx, db: tx, Scope: s}
	var p configPin
	err := tx.QueryRow(ctx, `SELECT data,config_digest,config_version,incarnation,recovery_pending,
   current_database(),(SELECT oid FROM pg_database WHERE datname=current_database()),session_user,clock_timestamp()
   FROM ensemble.workspaces WHERE tenant=$1 AND space=$2`, s.Tenant, s.Space).Scan(&t.Workspace, &p.Digest, &p.Version, &p.Incarnation, &p.Pending, &plan.Database, &plan.DatabaseOID, &plan.Owner, &t.Now)
	if errors.Is(err, pgx.ErrNoRows) {
		return RetirementPlan{}, ErrMissing
	}
	if err != nil {
		return RetirementPlan{}, err
	}
	var e Event
	var a Member
	if t.read(retirementLatest, &e, s.Tenant, s.Space) {
		t.read("SELECT data FROM ensemble.members WHERE tenant=$1 AND space=$2 AND id=$3", &a, s.Tenant, s.Space, e.Actor)
	}
	if t.failure != nil {
		return RetirementPlan{}, t.failure
	}
	plan.Authorization = retirementStatus(s, t.Workspace, p, e, a, t.Now)
	block := func(when bool, why string) {
		if when {
			plan.Blockers = append(plan.Blockers, why)
		}
	}
	block(!t.Workspace.Frozen, "workspace_open")
	block(p.Pending, "restore_pending")
	block(p.Version < 1 || !validRetirementDigest(p.Digest), "configuration_missing")
	block(t.Workspace.Held != 0, "unsettled_balance")
	block(plan.Authorization.State != "pending", "fresh_request_required")
	for _, check := range []struct{ name, condition string }{
		{"active_pool", "pool_logins WHERE retired_at IS NULL"},
		{"live_lease", "live_leases WHERE true"},
		{"unsettled_expense", "expenses WHERE data->>'state' IS DISTINCT FROM 'settled'"},
		{"uncertain_effect", "effects WHERE coalesce(data->>'state','') NOT IN ('confirmed','pending','queued','failed')"},
		{"open_incident", "incidents WHERE state='open'"},
		{"admitted_mission", "missions WHERE coalesce(data->>'state','') NOT IN ('paused','delivered','failed','archived','cancelled')"},
	} {
		var exists bool
		if !t.read("SELECT EXISTS(SELECT FROM ensemble."+check.condition+" AND tenant=$1 AND space=$2)", &exists, s.Tenant, s.Space) {
			return RetirementPlan{}, t.failure
		}
		block(exists, check.name)
	}
	plan.Collections, plan.Rows, err = retirementInventory(ctx, tx, s)
	return plan, err
}

func InspectRetirement(ctx context.Context, url string, s Scope) (plan RetirementPlan, err error) {
	err = retirementTx(ctx, url, s, func(tx pgx.Tx) error {
		var e error
		plan, e = retirementInspect(ctx, tx, s)
		return e
	})
	return
}

func prepareRetirement(ctx context.Context, tx pgx.Tx, r RetirementReview) (RetirementPlan, error) {
	plan, err := retirementInspect(ctx, tx, r.Scope)
	if err != nil {
		return RetirementPlan{}, err
	}
	if len(plan.Blockers) != 0 || plan.Authorization.Request != r.Request || plan.Authorization.Case != r.Case {
		return RetirementPlan{}, errRetirementClosed
	}
	plan.Review = fingerprint(r)
	// Empty approval and expected receipt fields are excluded from this digest.
	plan.Approval = fingerprint([]any{"retirement-plan-v1", plan})
	receipt, err := retirementReceipt(ctx, tx, r.Scope, plan.Approval, false)
	if err != nil {
		return RetirementPlan{}, err
	}
	plan.Expected = &receipt
	return plan, nil
}

func PlanRetirement(ctx context.Context, url string, r RetirementReview) (plan RetirementPlan, err error) {
	if !r.Valid() {
		return plan, ErrInvalid
	}
	err = retirementTx(ctx, url, r.Scope, func(tx pgx.Tx) error {
		var e error
		plan, e = prepareRetirement(ctx, tx, r)
		return e
	})
	return
}

func ApplyRetirement(ctx context.Context, url string, r RetirementReview, approval string) (RetirementReceipt, error) {
	if !r.Valid() || !validRetirementDigest(approval) {
		return RetirementReceipt{}, ErrInvalid
	}
	var receipt RetirementReceipt
	err := retirementTx(ctx, url, r.Scope, func(tx pgx.Tx) error {
		plan, err := prepareRetirement(ctx, tx, r)
		if err != nil {
			return err
		}
		if plan.Approval != approval {
			return errRetirementChanged
		}
		marked, err := tx.Exec(ctx, "INSERT INTO ensemble.retired_ids(kind,value,seal) SELECT kind,value,$3 FROM ("+guardInputs+") AS ids", r.Tenant, r.Space, approval)
		if err != nil {
			return err
		}
		if marked.RowsAffected() != plan.Expected.Guards {
			return errRetirementChanged
		}
		for _, c := range plan.Collections {
			tag, err := tx.Exec(ctx, "DELETE FROM ONLY ensemble."+c.Table+" WHERE tenant=$1 AND space=$2", r.Tenant, r.Space)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != c.Rows {
				return fmt.Errorf("%w (%s)", errRetirementChanged, c.Table)
			}
		}
		receipt, err = checkRetirement(ctx, tx, r.Scope, plan.Expected.Proof)
		if err != nil {
			return err
		}
		// The authorization has to survive the entire operation, including
		// verification. A timeout rolls back the rows and all guard records.
		var now time.Time
		if err := tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&now); err != nil {
			return err
		}
		if !now.Before(*plan.Authorization.Expires) {
			return errRetirementClosed
		}
		return nil
	})
	if err != nil {
		return RetirementReceipt{}, err
	}
	return receipt, nil
}

func VerifyRetirement(ctx context.Context, url string, s Scope, proof string) (RetirementReceipt, error) {
	if !validRetirementDigest(proof) {
		return RetirementReceipt{}, ErrInvalid
	}
	var receipt RetirementReceipt
	err := retirementTx(ctx, url, s, func(tx pgx.Tx) error {
		var e error
		receipt, e = checkRetirement(ctx, tx, s, proof)
		return e
	})
	if err != nil {
		return RetirementReceipt{}, err
	}
	return receipt, nil
}
