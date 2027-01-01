package core

import (
	"encoding/hex"
	"strings"
	"time"
)

// ResponseQuery identifies a provider's response object, never an HTTP
// request header, someone else's workspace, or an instruction to fetch it.
type ResponseQuery struct {
	Provider string `json:"provider"`
	SHA256   string `json:"responseSHA256"`
}

type ResponseTrace struct {
	Scope Scope `json:"scope"`
	ResponseQuery
	Multiple bool            `json:"multiple"`
	More     bool            `json:"more"`
	Matches  []ResponseMatch `json:"matches"`
}

type ResponseMatch struct {
	Mission  string               `json:"mission"`
	Revision int                  `json:"revision"`
	Owner    string               `json:"owner"`
	Attempt  string               `json:"attempt"`
	Executor string               `json:"executor,omitempty"`
	Pool     string               `json:"poolTag,omitempty"`
	Model    string               `json:"model"`
	Account  string               `json:"account"`
	Issued   time.Time            `json:"issued"`
	Expired  bool                 `json:"expired"`
	Input    int                  `json:"input"`
	Output   int                  `json:"output"`
	Reserved int64                `json:"reservedMicros"`
	Charged  int64                `json:"chargedMicros"`
	Request  string               `json:"requestSHA256,omitempty"`
	Chain    []DeliveryAssignment `json:"chain"`
}

const responsePage = 20

const responseLookupSQL = `SELECT id,data FROM ensemble.expenses
 WHERE response_digest=$1 AND tenant=$2 AND space=$3 AND response_digest IS NOT NULL
   AND split_part(data->>'provider','/',1)=$4
 ORDER BY id LIMIT $5`

// Preserve every visible match up to the bound. A repeated provider ID
// is a finding, not a basis for choosing a winner or editing a charge.
func (t *Tx) ResponseTrace(q ResponseQuery) (ResponseTrace, error) {
	var zero ResponseTrace
	if !t.Actor.Admin() {
		return zero, ErrDenied
	}
	if q.Provider != "openai" && q.Provider != "anthropic" || !usageHash(q.SHA256) {
		return zero, ErrInvalid
	}
	digest, _ := hex.DecodeString(q.SHA256)
	rows, err := t.db.Query(t.ctx, responseLookupSQL, digest, t.Tenant, t.Space, q.Provider, responsePage+1)
	if err != nil {
		return zero, err
	}
	defer rows.Close()
	var matches []Expense
	for rows.Next() {
		var attempt string
		var bill Expense
		if err := rows.Scan(&attempt, &bill); err != nil {
			return zero, err
		}
		if bill.ID != attempt || bill.Attempt != attempt || bill.State != "settled" || !ValidID(bill.Reference) ||
			!usageHash(bill.Account) || Digest([]byte(bill.Reference)) != q.SHA256 ||
			bill.Input < 1 || bill.Output < 0 || bill.Input > bill.Tokens || bill.Output > bill.Tokens-bill.Input ||
			bill.Charged < 1 || bill.Charged > bill.Reserved {
			return zero, ErrConflict
		}
		matches = append(matches, bill)
	}
	if err := rows.Err(); err != nil {
		return zero, err
	}
	if len(matches) == 0 {
		return zero, ErrMissing
	}
	trace := ResponseTrace{Scope: t.Scope, ResponseQuery: q, Multiple: len(matches) > 1, More: len(matches) > responsePage}
	for _, bill := range matches {
		// Fail closed on a withheld revision. In particular don't disclose
		// a hidden 21st delivery through the overflow bit.
		exposure, err := t.Inputs(bill.Attempt)
		if err != nil {
			return zero, err
		}
		if exposure.ID != bill.Attempt || exposure.Attempt != bill.Attempt || exposure.Mission != bill.Mission ||
			exposure.Task != bill.Task || exposure.Provider != bill.Provider {
			return zero, ErrConflict
		}
		m, err := t.Mission(bill.Mission)
		if err != nil {
			return zero, err
		}
		provider, model, _ := strings.Cut(bill.Provider, "/")
		if provider != q.Provider || model == "" || exposure.Revision < 1 || exposure.Revision > m.Revision || m.ID != bill.Mission {
			return zero, ErrConflict
		}
		chain, ok := t.assignmentChain(m.ID, exposure.Revision, bill.Task, nil)
		if !ok {
			return zero, ErrConflict
		}
		match := ResponseMatch{Mission: m.ID, Owner: m.Owner, Revision: exposure.Revision, Attempt: bill.Attempt, Model: model,
			Account: bill.Account, Issued: exposure.At, Executor: exposure.Executor, Pool: exposure.PoolTag, Expired: bill.Expired,
			Reserved: bill.Reserved, Charged: bill.Charged, Input: bill.Input, Output: bill.Output, Chain: chain}
		if exposure.Request != nil {
			if !usageHash(exposure.Request.Digest) {
				return zero, ErrConflict
			}
			match.Request = exposure.Request.Digest
		}
		if len(trace.Matches) < responsePage {
			trace.Matches = append(trace.Matches, match)
		}
	}
	return trace, t.failure
}
