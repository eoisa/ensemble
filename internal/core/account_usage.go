package core

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"time"
)

// AccountUsage combines all roles on the same billing pool. The account is
// the workspace's stable QuotaID, including across key rotations.
type AccountUsage struct {
	Provider         string    `json:"provider"`
	Account          string    `json:"account"`
	First            time.Time `json:"firstReservation"`
	Last             time.Time `json:"lastReservation"`
	Receipts         int64     `json:"receipts"`
	Input            int64     `json:"input"`
	Output           int64     `json:"output"`
	Charged          int64     `json:"chargedMicros"`
	ZeroUsage        int64     `json:"zeroUsage"`
	Unverified       int64     `json:"unverified"`
	UnverifiedMicros int64     `json:"unverifiedMicros"`
	Repeated         int64     `json:"repeatedReferences"`
	Held             int64     `json:"held"`
	Unknown          int64     `json:"unknown"`
	HeldMicros       int64     `json:"heldMicros"`
}

// UsageReport binds a single read of the entire mission, including superseded
// revisions. It describes the local ledger, never a provider's statement.
type UsageReport struct {
	Scope      Scope          `json:"scope"`
	Mission    string         `json:"mission"`
	Revision   int            `json:"revision"`
	Generation int            `json:"generation"`
	State      string         `json:"state"`
	Spent      int64          `json:"spentMicros"`
	Held       int64          `json:"heldMicros"`
	Unpriced   int64          `json:"unpricedAttempts"`
	Accounts   []AccountUsage `json:"accounts"`
	Ledger     string         `json:"ledgerSHA256"`
	Eligible   bool           `json:"comparable"`
}

func usageHash(v string) bool {
	if len(v) != 64 || strings.ToLower(v) != v {
		return false
	}
	_, err := hex.DecodeString(v)
	return err == nil
}

// Consistent checks the report before presentation or use. A matching
// account total cannot make a partial or duplicated response acceptable.
func (r UsageReport) Consistent() bool {
	if !r.Scope.Valid() || !ValidID(r.Mission) || !ValidID(r.State) || r.Revision < 1 || r.Generation < 1 || !usageHash(r.Ledger) ||
		r.Held < 0 || r.Spent < 0 || r.Unpriced < 0 || r.Accounts == nil || r.Eligible != r.Comparable() {
		return false
	}
	spent, held := r.Spent, r.Held
	seen := map[string]bool{}
	for _, a := range r.Accounts {
		if (a.Provider != "openai" && a.Provider != "anthropic") || seen[a.Account] || !usageHash(a.Account) ||
			a.First.IsZero() || a.Last.Before(a.First) || a.Input < 0 || a.Output < 0 || a.Receipts < 0 || a.ZeroUsage < 0 ||
			a.Unverified < 0 || a.UnverifiedMicros < 0 || a.Held < 0 || a.Unknown < 0 || a.Repeated < 0 || a.Repeated > a.Receipts ||
			a.Charged < a.UnverifiedMicros || a.Charged > spent || a.HeldMicros < 0 || a.HeldMicros > held ||
			(a.Held > 0 || a.Unknown > 0) != (a.HeldMicros > 0) ||
			(a.Receipts == 0 && (a.Input != 0 || a.Output != 0 || a.Charged != a.UnverifiedMicros)) ||
			a.Input < a.Receipts || a.Charged-a.UnverifiedMicros < a.Receipts {
			return false
		}
		seen[a.Account] = true
		spent -= a.Charged
		held -= a.HeldMicros
	}
	return spent == 0 && held == 0
}

func (r UsageReport) Comparable() bool {
	switch r.State {
	case "delivered", "cancelled", "archived", "blocked", "paused":
	default:
		return false
	}
	if r.Held != 0 || len(r.Accounts) == 0 {
		return false
	}
	for _, a := range r.Accounts {
		if a.Held != 0 || a.Unknown != 0 || a.Unverified != 0 || a.Repeated != 0 || a.Receipts == 0 {
			return false
		}
	}
	return true
}

type usageKey struct{ provider, account string }
type usageLedger struct {
	report      UsageReport
	accounts    map[usageKey]*AccountUsage
	seen        map[[2]string]bool
	spent, held int64
}

func newUsageLedger(s Scope, m Mission) *usageLedger {
	return &usageLedger{
		report: UsageReport{Scope: s, Mission: m.ID, Revision: m.Revision, Generation: m.Generation, State: m.State,
			Spent: m.Spent, Held: m.Held, Accounts: []AccountUsage{}},
		accounts: map[usageKey]*AccountUsage{}, seen: map[[2]string]bool{},
	}
}

func (u *usageLedger) add(e Expense) error {
	if e.Mission != u.report.Mission || !ValidID(e.ID) || e.ID != e.Attempt || e.At.IsZero() ||
		e.Charged < 0 || e.Reserved < e.Charged || e.Input < 0 || e.Output < 0 {
		return ErrConflict
	}
	switch e.State {
	case "held", "unknown":
		if e.Charged != 0 || e.Input != 0 || e.Output != 0 || e.Reserved > u.report.Held-u.held {
			return ErrConflict
		}
		u.held += e.Reserved
	case "settled":
		if e.Charged > u.report.Spent-u.spent {
			return ErrConflict
		}
		u.spent += e.Charged
	default:
		return ErrConflict
	}
	provider, model, _ := strings.Cut(e.Provider, "/")
	if provider != "openai" && provider != "anthropic" {
		application := provider == "application" && e.Account == "desktop-application" && slices.Contains(ApplicationRoles("change"), model)
		if e.Reserved != 0 || (e.Account != "" && e.Account != "local-device" && !application) {
			return ErrConflict
		}
		u.report.Unpriced++
		return nil
	}
	if model == "" || e.Reserved == 0 || !usageHash(e.Account) {
		return ErrConflict
	}
	key := usageKey{provider, e.Account}
	a := u.accounts[key]
	at := e.At.UTC()
	if a == nil {
		a = &AccountUsage{Provider: provider, Account: e.Account, First: at, Last: at}
		u.accounts[key] = a
	}
	if at.Before(a.First) {
		a.First = at
	}
	if at.After(a.Last) {
		a.Last = at
	}
	switch {
	case e.State == "held":
		a.Held++
		a.HeldMicros += e.Reserved
	case e.State == "unknown":
		a.Unknown++
		a.HeldMicros += e.Reserved
	case e.Input == 0 && e.Output == 0 && e.Charged == 0:
		// E.g. a rate limit before inference. No token receipt to match.
		a.ZeroUsage++
	default:
		a.Charged += e.Charged
		if e.Input == 0 || e.Charged == 0 || !ValidID(e.Reference) || e.Input > e.Tokens || e.Output > e.Tokens-e.Input {
			// Includes uncertain attempts that a human charged at the maximum.
			// Their reference can be a private note. Never include it in a report.
			a.Unverified++
			a.UnverifiedMicros += e.Charged
			return nil
		}
		ref := [2]string{provider, e.Reference}
		if u.seen[ref] {
			a.Repeated++
		}
		u.seen[ref] = true
		a.Receipts++
		a.Input += int64(e.Input)
		a.Output += int64(e.Output)
	}
	return nil
}

func (u *usageLedger) finish(rows string) (UsageReport, error) {
	r := u.report
	if u.spent != r.Spent || u.held != r.Held {
		return UsageReport{}, ErrConflict
	}
	for _, a := range u.accounts {
		r.Accounts = append(r.Accounts, *a)
	}
	slices.SortFunc(r.Accounts, func(a, b AccountUsage) int {
		return cmp.Or(cmp.Compare(a.Provider, b.Provider), cmp.Compare(a.Account, b.Account))
	})
	r.Eligible = r.Comparable()
	r.Ledger = fingerprint([]any{"ensemble-account-usage-v1", r, rows})
	return r, nil
}

// AccountUsage runs in the caller's read snapshot. Stream expenses in a
// stable order, independent of the paged activity view and its cursors.
func (t *Tx) AccountUsage(m Mission) (UsageReport, error) {
	if !t.Actor.Admin() {
		return UsageReport{}, ErrDenied
	}
	rows, err := t.db.Query(t.ctx, `SELECT id,data FROM ensemble.expenses
 WHERE tenant=$1 AND space=$2 AND mission=$3 ORDER BY id COLLATE "C"`, t.Tenant, t.Space, m.ID)
	if err != nil {
		return UsageReport{}, err
	}
	defer rows.Close()
	u := newUsageLedger(t.Scope, m)
	hash := sha256.New()
	enc := json.NewEncoder(hash)
	for rows.Next() {
		var id string
		var e Expense
		if err := rows.Scan(&id, &e); err != nil {
			return UsageReport{}, err
		}
		if id != e.ID {
			return UsageReport{}, ErrConflict
		}
		if err := u.add(e); err != nil {
			return UsageReport{}, err
		}
		e.At = e.At.UTC()
		if e.Input == 0 {
			e.Reference = ""
		}
		if err := enc.Encode(e); err != nil {
			return UsageReport{}, err
		}
	}
	if err := rows.Err(); err != nil {
		return UsageReport{}, err
	}
	return u.finish(hex.EncodeToString(hash.Sum(nil)))
}
