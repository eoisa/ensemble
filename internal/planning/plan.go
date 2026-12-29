// Package planning evaluates proposed synchronized waves of model calls
// against configured limits. No credentials, worker leases or live usage
// records are consulted.
package planning

import (
	"errors"
	"fmt"
	"maps"
	"math/big"
	"slices"
	"sort"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
)

type Workload struct {
	core.Scope
	Minutes int             `json:"minutes"`
	Budget  int64           `json:"missionBudgetMicros"`
	Roles   map[string]Load `json:"roles"`
}
type Load struct {
	Workers int `json:"workers"`
	Input   int `json:"input"`
	Output  int `json:"output"`
}
type Limit struct {
	Need  int64 `json:"required"`
	Cap   int64 `json:"configured"`
	Short int64 `json:"shortfall"`
}
type Pool struct {
	ID       int      `json:"pool"`
	Provider string   `json:"provider"`
	Roles    []string `json:"roles"`
	Requests Limit    `json:"requestsPerMinute"`
	Tokens   Limit    `json:"reservedTokensPerMinute"`
	Active   Limit    `json:"concurrentCalls"`
}
type Wave struct {
	Workers         int            `json:"workers"`
	ByRole          map[string]int `json:"workersByRole"`
	Gates           []int          `json:"approvalPath"`
	OptIn           bool           `json:"requiresLargeRunOptIn"`
	Slots           Limit          `json:"slots"`
	Pools           []Pool         `json:"pools"`
	EstimatedTokens int64          `json:"estimatedTokensPerMinute"`
	EstimatedUSD    string         `json:"estimatedUSD"`
	MaxUSD          string         `json:"maximumUSD"`
	MaxWaveUSD      string         `json:"maximumOneWaveUSD"`
	OverBudgetUSD   string         `json:"overEffectiveBudgetUSD"`
	Fits            bool           `json:"fitsConfiguredLimits"`
}
type Result struct {
	Source             string `json:"source"`
	Minutes            int    `json:"minutes"`
	EffectiveBudgetUSD string `json:"effectiveBudgetUSD"`
	Requested          Wave   `json:"requested"`
	Reduced            *Wave  `json:"reduced,omitempty"`
	Caveat             string `json:"scope"`
}

func Evaluate(cfg *config.Config, w Workload) (Result, error) {
	if cfg == nil || cfg.Validate() != nil {
		return Result{}, errors.New("invalid deployment configuration")
	}
	ws := cfg.Workspace(w.Scope)
	if ws == nil || ws.Policy.MaxWorkers < 1 {
		return Result{}, errors.New("select an existing tenant and workspace")
	}
	if w.Minutes < 1 || w.Minutes > 1440 || w.Budget < 1 || len(w.Roles) == 0 {
		return Result{}, errors.New("provide 1 to 1440 minutes, a positive budget and at least one role")
	}
	total := 0
	for role, load := range w.Roles {
		r, ok := ws.Routes[role]
		if !ok {
			return Result{}, errors.New("unknown or unconfigured role")
		}
		if load.Workers < 1 || load.Workers > 35000-total || load.Input < 1 || load.Output < 1 || load.Input > r.MaxInput || load.Output > r.MaxOutput {
			return Result{}, fmt.Errorf("require at most 35000 workers overall and positive counts within the configured token ceilings for %s", role)
		}
		total += load.Workers
	}
	ceiling := min(ws.Policy.Budget, w.Budget)
	plan := Result{Source: "offline_configured_limits", Minutes: w.Minutes, EffectiveBudgetUSD: dollars(big.NewInt(ceiling)),
		Caveat: "One synchronized model call per listed worker per minute. Assumes idle pools, zero prior spend and no carryover. Excludes unlisted roles, retries, tools and infrastructure. No authorization or active worker evidence."}
	plan.Requested = w.size(ws, total, total, ceiling)
	if !plan.Requested.Fits {
		// At least one of each role is retained. Scaling by a common fraction
		// makes every constraint monotonic, including the rounded per-turn cost.
		firstFailure := sort.Search(total, func(i int) bool { return !w.size(ws, i+1, total, ceiling).Fits })
		if firstFailure > 0 {
			reduced := w.size(ws, firstFailure, total, ceiling)
			plan.Reduced = &reduced
		}
	}
	return plan, nil
}

func dollars(v *big.Int) string {
	var whole, fraction big.Int
	whole.QuoRem(v, big.NewInt(core.Micro), &fraction)
	return fmt.Sprintf("%s.%06d", whole.String(), fraction.Int64())
}

func window(cost int64, minutes int) *big.Int {
	return new(big.Int).Mul(big.NewInt(cost), big.NewInt(int64(minutes)))
}

func (w Workload) size(ws *config.Workspace, step, total int, ceiling int64) Wave {
	out := Wave{Fits: true, ByRole: map[string]int{}, Gates: []int{}}
	indices := map[string]int{}
	var estimated, maximum int64
	for _, role := range slices.Sorted(maps.Keys(w.Roles)) {
		l := w.Roles[role]
		n := max(1, int(int64(l.Workers)*int64(step)/int64(total)))
		out.ByRole[role] = n
		out.Workers += n
		r := ws.Routes[role]
		q := r.Quote()
		i, ok := indices[q.Account]
		if !ok {
			i = len(out.Pools)
			indices[q.Account] = i
			out.Pools = append(out.Pools, Pool{ID: i + 1, Provider: r.Provider, Requests: Limit{Cap: int64(q.RequestsPerMinute)}, Tokens: Limit{Cap: int64(q.TokensPerMinute)}, Active: Limit{Cap: int64(q.Concurrent)}})
		}
		p := &out.Pools[i]
		p.Roles = append(p.Roles, role)
		p.Requests.Need += int64(n)
		p.Tokens.Need += int64(q.Tokens) * int64(n)
		p.Active.Need += int64(n)
		out.EstimatedTokens += int64(l.Input+l.Output) * int64(n)
		// At most 35,000 calls times 2.2 million tokens at 100,000
		// microdollars per token. One wave fits int64. A full day may not.
		estimated += r.Cost(l.Input, l.Output) * int64(n)
		maximum += q.MaxCost * int64(n)
	}
	check := func(l *Limit) {
		l.Short = max(0, l.Need-l.Cap)
		if l.Short > 0 {
			out.Fits = false
		}
	}
	for i := range out.Pools {
		p := &out.Pools[i]
		check(&p.Requests)
		check(&p.Tokens)
		check(&p.Active)
	}
	out.OptIn = out.Workers > 1000
	out.Slots = Limit{Need: int64(out.Workers), Cap: int64(ws.Policy.MaxWorkers)}
	if !ws.Policy.AllowLarge {
		out.Slots.Cap = min(out.Slots.Cap, 1000)
	}
	check(&out.Slots)
	for current := 16; current < out.Workers; {
		current = min(out.Workers, core.NextWorkerLimit(current))
		out.Gates = append(out.Gates, current)
	}
	out.EstimatedUSD = dollars(window(estimated, w.Minutes))
	out.MaxWaveUSD = dollars(big.NewInt(maximum))
	cost := window(maximum, w.Minutes)
	out.MaxUSD = dollars(cost)
	gap := new(big.Int).Sub(cost, big.NewInt(ceiling))
	if gap.Sign() > 0 {
		out.Fits = false
	} else {
		gap.SetInt64(0)
	}
	out.OverBudgetUSD = dollars(gap)
	return out
}
