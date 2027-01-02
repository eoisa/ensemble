package core

import (
	"maps"
	"slices"
	"time"
)

// Forecast is a read-only calculation against one snapshot of capacity. It
// never creates a lease, sends work, reserves funds or changes an approval.
type Forecast struct {
	Mission            string          `json:"mission"`
	Revision           int             `json:"revision"`
	Generation         int             `json:"generation"`
	At                 time.Time       `json:"at"`
	State              string          `json:"state"`
	Slots              int             `json:"slots"`
	Free               int             `json:"free"`
	Leased             int             `json:"leased"`
	Ready              int             `json:"ready"`
	Considered         int             `json:"considered"`
	Fits               int             `json:"fits"`
	Budget             int64           `json:"budget"`
	Remaining          int64           `json:"remaining"`
	WorkspaceRemaining int64           `json:"workspaceRemaining"`
	Available          int64           `json:"available"`
	Reserve            int64           `json:"reserve"`
	MaxTurn            int64           `json:"maxTurn"`
	BudgetLimited      int             `json:"budgetLimited"`
	RateLimited        int             `json:"rateLimited"`
	RetryLimited       int             `json:"retryLimited,omitempty"`
	Unpriced           int             `json:"unpriced"`
	Routes             []RouteCapacity `json:"routes,omitempty"`
}

type RouteCapacity struct {
	RetryAt        *time.Time `json:"retryAt,omitempty"`
	Review         bool       `json:"review,omitempty"`
	Role           string     `json:"role"`
	Provider       string     `json:"provider"`
	Pool           int        `json:"pool"`
	Price          int64      `json:"price"`
	Tokens         int        `json:"tokens"`
	RequestsLeft   int64      `json:"requestsLeft"`
	TokensLeft     int64      `json:"tokensLeft"`
	ConcurrentLeft int64      `json:"concurrentLeft"`
}

func DeviceQuote() Quote {
	return Quote{Provider: "local/" + DeviceModel, Account: "local-device", Tokens: 16384, RequestsPerMinute: DeviceCalls, TokensPerMinute: DeviceCalls * 16384, Concurrent: 2}
}

func (t *Tx) Forecast(m Mission) (Forecast, error) {
	if !t.canControl(m) && !t.Actor.Security() {
		return Forecast{}, ErrDenied
	}
	if m.Withheld >= m.Revision || !t.sourcesClear(m) {
		return Forecast{}, ErrMissing
	}
	if !t.ownerAuthorized(m) {
		return Forecast{}, ErrDenied
	}
	return t.preview(m)
}

func (t *Tx) preview(m Mission) (Forecast, error) {
	totals := t.counts(m)
	f := Forecast{Mission: m.ID, Revision: m.Revision, Generation: m.Generation, At: t.Now, State: m.State, Slots: m.Slots, Free: t.available(m), Leased: totals.Leased, Ready: totals.Ready, Budget: m.Budget,
		Remaining: max(0, m.Budget-m.Held-m.Spent), WorkspaceRemaining: max(0, t.Workspace.Budget-t.Workspace.Held-t.Workspace.Spent)}
	f.Available = min(f.Remaining, f.WorkspaceRemaining)
	accounts := map[string]accountUse{}
	pools := map[string]int{}
	prices := map[string]Quote{}
	if m.ChoosingOnAccount() {
		for _, r := range m.EvaluationChoice.Readers {
			q := t.prices[r.Role]
			if readerFor(r.Role, q) != r {
				return Forecast{}, ErrDenied
			}
			prices[r.Role] = q
		}
	} else if m.ApplicationModel != nil {
		for _, role := range m.Roles {
			q, err := m.ApplicationQuote(role)
			if err != nil {
				return Forecast{}, err
			}
			prices[role] = q
		}
	} else if m.Mode == Connected {
		for _, role := range slices.Sorted(maps.Keys(t.prices)) {
			if len(m.Roles) > 0 && !slices.Contains(m.Roles, role) || m.Deliverable == "report" && role == "builder" {
				continue
			}
			prices[role] = t.prices[role]
		}
	} else if m.LocalModel != "" {
		prices["device"] = DeviceQuote()
	}
	for _, role := range slices.Sorted(maps.Keys(prices)) {
		q := prices[role]
		if q.Account == "" || q.MaxCost < 0 {
			return Forecast{}, ErrInvalid
		}
		if _, ok := accounts[q.Account]; !ok {
			accounts[q.Account] = t.usage(q.Account)
			pools[q.Account] = len(pools) + 1
		}
		use := accounts[q.Account]
		f.MaxTurn = max(f.MaxTurn, q.MaxCost)
		// Expose an ordinal instead of an account identifier or credential hash.
		f.Routes = append(f.Routes, RouteCapacity{Role: role, Provider: q.Provider, Pool: pools[q.Account], Price: q.MaxCost, Tokens: q.Tokens,
			RequestsLeft: max(0, int64(q.RequestsPerMinute)-use.Requests), TokensLeft: max(0, int64(q.TokensPerMinute)-use.Tokens), ConcurrentLeft: max(0, int64(q.Concurrent)-use.Active)})
		if use.Pause != nil {
			r := &f.Routes[len(f.Routes)-1]
			r.RetryAt = &use.Pause.Until
			r.Review = use.Pause.Review != ""
		}
	}
	if t.Workspace.Frozen {
		f.State = "frozen"
	} else if !t.Now.Before(m.Expires) && !m.Terminal() {
		f.State = "expired"
	}
	if f.Free == 0 || totals.Ready == 0 || m.Terminal() {
		return f, t.failure
	}
	// Use exactly the admission order, excluding attempts whose retry time has
	// not arrived. Bound work to the first free-slot window, up to 35,000 roles.
	const ready = ` FROM ensemble.tasks
  WHERE tenant=$1 AND space=$2 AND mission=$3 AND task_revision=$4 AND worker_state='ready' AND ready_at<=$5
  ORDER BY verifier DESC,ready_at,id LIMIT $6`
	args := []any{t.Tenant, t.Space, m.ID, m.Revision, t.Now, min(f.Free, totals.Ready, 35000)}
	if m.Mode == Evaluation && m.Corpus != nil && m.Corpus.Matrix != "" {
		// The first reissue over the shared allowance blocks the rest of
		// the batch, including any first attempts behind that assignment.
		retries := orderedPage[bool](t, `SELECT data ? 'pack' AND coalesce(data->>'attempt','') <> ''`+ready, args...)
		f.Considered = len(retries)
		used := m.MatrixRetries
		for _, retry := range retries {
			if retry {
				if used >= m.Corpus.Retries {
					f.RetryLimited = f.Considered - f.Fits
					break
				}
				used++
			}
			f.Fits++
		}
		return f, t.failure
	}
	candidates := orderedPage[string](t, `SELECT data->>'role'`+ready, args...)
	f.Considered = len(candidates)
	deviceTurns := m.DeviceTurns
	appCalls := m.ApplicationCalls
	for i, role := range candidates {
		if role == "tool" || role == "verifier" || m.Mode == Evaluation && !m.ChoosingOnAccount() || m.Mode == Local && m.LocalModel == "" {
			f.Fits++
			continue
		}
		if m.ApplicationModel != nil && appCalls >= m.ApplicationModel.MaxCalls {
			f.RateLimited++
			continue
		}
		if m.ChoosingOnAccount() {
			c := m.EvaluationChoice
			if c.Allocated != c.reading() {
				f.RateLimited++
				continue
			}
			role = c.Readers[c.reading()].Role
		} else if m.LocalModel != "" {
			if deviceTurns >= DeviceCalls {
				f.RateLimited++
				continue
			}
			role = "device"
		}
		q, ok := prices[role]
		if !ok {
			f.Unpriced += len(candidates) - i
			break
		}
		if q.MaxCost > f.Available-f.Reserve {
			if m.Held == 0 && f.Fits == 0 {
				// With no outstanding holds the scheduler blocks at this
				// task. Do not count cheaper siblings behind the blocker.
				f.BudgetLimited += len(candidates) - i
				break
			}
			f.BudgetLimited++
			continue
		}
		use := accounts[q.Account]
		if !use.fits(q) {
			f.RateLimited++
			continue
		}
		use.Active++
		use.Requests++
		use.Tokens += int64(q.Tokens)
		accounts[q.Account] = use
		f.Fits++
		f.Reserve += q.MaxCost
		if m.ApplicationModel != nil {
			appCalls++
		}
		if m.LocalModel != "" {
			deviceTurns++
		}
	}
	return f, t.failure
}
