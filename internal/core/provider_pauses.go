package core

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"time"
)

// Throttle comes from the authenticated provider transport only. A model
// action has no field for setting or lifting a limit.
type Throttle struct {
	Delay        time.Duration
	After        time.Time
	Billing      bool
	DelayUnknown bool
}

type accountPause struct {
	Notice string    `json:"notice"`
	Until  time.Time `json:"until"`
	Review string    `json:"review"`
	Level  int       `json:"level"`
}

func (a accountPause) active(now time.Time) bool {
	return a.Review != "" || a.Until.After(now)
}
func (a accountPause) explanation() string {
	switch a.Review {
	case "billing":
		return "The model account reached a billing or usage limit. An administrator must review it in Workspace."
	case "delay":
		return "The provider requested a delay outside the supported range. Check the model account in Workspace."
	}
	return "The model account is waiting until " + a.Until.UTC().Format(time.RFC3339Nano) + "."
}

// Simultaneous rejections belong to one wave. They may extend a pause
// but never multiply its exponent or reduce an existing minimum. There is
// no new spending authorization when a wait expires.
func (t *Tx) recordThrottle(e Expense, limit Throttle) accountPause {
	var a accountPause
	t.get("provider_pauses", e.Account, &a)
	if !a.active(t.Now) {
		if a.Until.Before(t.Now.Add(-time.Minute)) {
			a.Level = 0
		}
		a.Level = min(6, a.Level+1)
	}
	if limit.Billing {
		a.Review = "billing"
	} else if limit.DelayUnknown && a.Review == "" {
		a.Review = "delay"
	}
	delay := max(time.Duration(0), limit.Delay)
	if a.Review == "" {
		// Jitter is for avoiding synchronized retries, never for identity.
		delay = max(delay, time.Second*(1<<max(a.Level, 1))+time.Duration(rand.IntN(501))*time.Millisecond)
	}
	next := t.Now.Add(delay).UTC()
	if limit.After.After(next) {
		next = limit.After.UTC()
	}
	if next.After(a.Until) {
		a.Until = next
	}
	a.Notice = ID("notice")
	t.save("provider_pauses", e.Account, a)
	t.record(Event{Kind: "provider.limited", Mission: e.Mission, Actor: e.Attempt, Subject: a.Notice, Detail: a.explanation()})
	return a
}

// ProviderNotice deliberately contains configured roles and an opaque
// review ID only. Account fingerprints and raw errors stay out of responses.
type ProviderNotice struct {
	Notice string    `json:"notice"`
	Roles  []string  `json:"roles"`
	Until  time.Time `json:"until"`
	Review string    `json:"review,omitempty"`
	Detail string    `json:"detail"`
}

func (t *Tx) ProviderNotices() []ProviderNotice {
	if !t.Actor.Security() || len(t.prices) == 0 {
		return nil
	}
	roles := map[string][]string{}
	for role, q := range t.prices {
		if q.Account != "" {
			roles[q.Account] = append(roles[q.Account], role)
		}
	}
	var out []ProviderNotice
	for _, account := range slices.Sorted(maps.Keys(roles)) {
		var a accountPause
		if t.get("provider_pauses", account, &a) && a.active(t.Now) {
			slices.Sort(roles[account])
			out = append(out, ProviderNotice{a.Notice, roles[account], a.Until, a.Review, a.explanation()})
		}
	}
	return out
}

type ProviderReview struct {
	Role   string `json:"role"`
	Notice string `json:"notice"`
	Reason string `json:"reason"`
}

func (t *Tx) ReviewProvider(in ProviderReview) (Receipt, error) {
	if !t.Actor.Admin() {
		return Receipt{}, ErrDenied
	}
	q, ok := t.prices[in.Role]
	if !ok || q.Account == "" || !ValidID(in.Notice) || !validText(in.Reason, 240) {
		return Receipt{}, ErrInvalid
	}
	var a accountPause
	if !t.get("provider_pauses", q.Account, &a) || a.Notice != in.Notice || a.Review == "" {
		return Receipt{}, ErrConflict
	}
	// Review only clears the human condition. A valid Retry-After minimum
	// survives review, credential replacement and deployment restarts.
	a.Review = ""
	a.Notice = ID("notice")
	t.save("provider_pauses", q.Account, a)
	t.record(Event{Kind: "provider.reviewed", Private: true, Subject: in.Notice, Detail: in.Role + " · " + in.Reason})
	t.Event("", "provider.review-cleared", "Administrator reviewed the account used by "+in.Role+". Blocked missions remain stopped.")
	return Receipt{ID: in.Notice, State: "reviewed"}, t.failure
}

// Authorize a paid start at the last database boundary. A cooling pool
// discovered after admission releases an unsent reservation. Already-started
// calls retain their holds until actual settlement, including after a pause.
func (t *Tx) startModels(m Mission, rows []leaseRow) (bool, error) {
	if m.Mode != Connected {
		return false, nil
	}
	var attempts []string
	accounts := map[string]bool{}
	for _, row := range rows {
		if row.expense.Account != "" {
			accounts[row.expense.Account] = true
			attempts = append(attempts, row.expense.Attempt)
		}
	}
	if len(attempts) == 0 {
		return false, nil
	}
	pauses := list[accountPause](t, `SELECT data FROM isa.provider_pauses
  WHERE tenant=$1 AND space=$2 AND id=ANY($3)`, t.Tenant, t.Space, slices.Collect(maps.Keys(accounts)))
	if t.failure != nil {
		return false, t.failure
	}
	for _, a := range pauses {
		if !a.active(t.Now) {
			continue
		}
		// The engine splits rejected groups and checks each member alone.
		if len(rows) > 1 {
			return false, ErrLimit
		}
		x, e := rows[0].task, rows[0].expense
		var sent bool
		if !t.read("SELECT EXISTS(SELECT 1 FROM isa.model_starts WHERE tenant=$1 AND space=$2 AND attempt=$3)", &sent, t.Tenant, t.Space, e.Attempt) || sent {
			return false, ErrStale
		}
		if err := t.applyCharge(&m, e, "Not sent · account paused", 0); err != nil {
			return false, err
		}
		x.State = "ready"
		x.Epoch++
		x.Until = time.Time{}
		x.ReadyAt = a.Until
		t.putTask(&x)
		t.record(Event{Actor: e.Attempt, Mission: m.ID, Subject: x.ID, Kind: "attempt.deferred", Detail: a.explanation()})
		if a.Review != "" {
			t.invalidate(&m, "blocked", a.explanation())
		} else {
			t.putMission(&m)
		}
		return true, t.failure
	}
	var inserted int
	if !t.read(`WITH started AS (
  INSERT INTO isa.model_starts(tenant,space,attempt,started_at)
  SELECT $1,$2,unnest($3::text[]),$4
  ON CONFLICT DO NOTHING RETURNING 1)
  SELECT count(*) FROM started`, &inserted, t.Tenant, t.Space, attempts, t.Now) {
		return false, fmt.Errorf("could not authorize provider attempt: %w", t.failure)
	}
	if inserted != len(attempts) {
		return false, ErrStale
	}
	return false, nil
}
