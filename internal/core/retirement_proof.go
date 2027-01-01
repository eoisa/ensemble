package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	"github.com/jackc/pgx/v5"
)

const guardInputs = `
 SELECT 'scope'::text AS kind,encode(sha256(convert_to(tenant||':'||space,'UTF8')),'hex') AS value
   FROM ensemble.workspaces WHERE tenant=$1 AND space=$2
 UNION ALL
 SELECT 'login',encode(sha256(convert_to(principal::text,'UTF8')),'hex')
   FROM ensemble.pool_logins WHERE tenant=$1 AND space=$2
 UNION ALL
 SELECT 'account',encode(sha256(convert_to(account,'UTF8')),'hex')
   FROM ensemble.provider_accounts WHERE tenant=$1 AND space=$2
 UNION ALL
 SELECT 'key',encode(sha256(convert_to(credential,'UTF8')),'hex')
   FROM ensemble.provider_keys WHERE tenant=$1 AND space=$2`

// Compute once from the source records and then from the independent
// fence registry. A restore is incomplete if either side is wrong.
func retirementReceipt(ctx context.Context, tx pgx.Tx, s Scope, approval string, saved bool) (RetirementReceipt, error) {
	proof := RetirementReceipt{Scope: s, Approval: approval}
	q, args := guardInputs, []any{s.Tenant, s.Space}
	if saved {
		q = "SELECT kind,value FROM ensemble.retired_ids WHERE seal=$1"
		args = []any{approval}
	}
	rows, err := tx.Query(ctx, `SELECT kind,value FROM (`+q+`) AS ids ORDER BY kind COLLATE "C",value COLLATE "C"`, args...)
	if err != nil {
		return RetirementReceipt{}, err
	}
	defer rows.Close()
	h := sha256.New()
	for rows.Next() {
		var kind, value string
		if err := rows.Scan(&kind, &value); err != nil {
			return RetirementReceipt{}, err
		}
		h.Write([]byte(kind + ":" + value + "\n"))
		proof.Guards++
	}
	if err = rows.Err(); err != nil {
		return RetirementReceipt{}, err
	}
	if proof.Guards < 1 {
		return RetirementReceipt{}, errRetirementProof
	}
	proof.Proof = fingerprint([]any{"retirement-proof-v1", proof, hex.EncodeToString(h.Sum(nil))})
	return proof, nil
}

func checkRetirement(ctx context.Context, tx pgx.Tx, s Scope, expected string) (RetirementReceipt, error) {
	var approval string
	if err := tx.QueryRow(ctx, `SELECT seal FROM ensemble.retired_ids WHERE kind='scope' AND value=$1`, Digest([]byte(s.Tenant+":"+s.Space))).Scan(&approval); err != nil {
		return RetirementReceipt{}, errRetirementProof
	}
	receipt, err := retirementReceipt(ctx, tx, s, approval, true)
	if err != nil {
		return RetirementReceipt{}, err
	}
	if receipt.Proof != expected {
		return RetirementReceipt{}, errRetirementProof
	}
	_, rows, err := retirementInventory(ctx, tx, s)
	if err != nil {
		return RetirementReceipt{}, err
	}
	if rows != 0 {
		return RetirementReceipt{}, errRetirementProof
	}
	return receipt, nil
}
