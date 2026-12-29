package planning

import (
	"encoding/json"
	"math/rand/v2"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/strictjson"
)

func example(t *testing.T) (*config.Config, Workload) {
	t.Helper()
	cfg, err := config.Read("../../examples/sizing/accounts.json")
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open("../../examples/sizing/load.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var w Workload
	if err = strictjson.Decode(f, &w, 65536); err != nil {
		t.Fatal(err)
	}
	return cfg, w
}
func TestBudgetAndSharedPools(t *testing.T) {
	c, w := example(t)
	r, err := Evaluate(c, w)
	if err != nil {
		t.Fatal(err)
	}
	q := r.Requested
	if q.Workers != 35000 || !slices.Equal(q.Gates, []int{100, 1000, 5000, 10000, 25000, 35000}) || !q.OptIn || q.Fits || q.EstimatedTokens != 227500000 || q.EstimatedUSD != "17850.000000" || q.MaxUSD != "27300.000000" || q.OverBudgetUSD != "3300.000000" || q.MaxWaveUSD != "910.000000" || len(q.Pools) != 2 {
		t.Fatal(q)
	}
	p := q.Pools[0]
	if p.Active.Short != 1500 || p.Tokens.Short != 7500000 || p.Requests.Short != 0 || !slices.Equal(p.Roles, []string{"analyst", "researcher"}) || q.Pools[1].Active.Short != 0 {
		t.Fatal(q.Pools)
	}
	if r.Reduced == nil || r.Reduced.Workers != 30767 || r.Reduced.MaxUSD != "23998.260000" || !r.Reduced.Fits {
		t.Fatal(r.Reduced)
	}
	b, _ := json.Marshal(r)
	for _, secret := range []string{"EXAMPLE_", "fictional", "example-identity", strings.Repeat("a", 64), c.Workspaces[0].Routes["lead"].QuotaID()} {
		if strings.Contains(string(b), secret) {
			t.Fatal("exposed deployment identity")
		}
	}
	c.Workspaces[0].Policy.AllowLarge = false
	p2, err := Evaluate(c, w)
	if err != nil || p2.Requested.Slots.Short != 34000 || p2.Reduced == nil || p2.Reduced.Workers != 1000 || p2.Reduced.OptIn {
		t.Fatal(p2, err)
	}
	c.Workspaces[0].Policy.Budget = 5
	p3, err := Evaluate(c, w)
	if err != nil || p3.EffectiveBudgetUSD != "0.000005" || p3.Reduced != nil || p3.Requested.Fits {
		t.Fatal(p3, err)
	}
}
func TestNoOverflowOrRoundingLoss(t *testing.T) {
	c, w := example(t)
	w.Minutes = 1440
	w.Roles = map[string]Load{"reviewer": {35000, 2000000, 200000}}
	r := c.Workspaces[0].Routes["reviewer"]
	r.MaxInput = 2000000
	r.MaxOutput = 200000
	r.InputRate = 100000000000
	r.OutputRate = r.InputRate
	c.Workspaces[0].Routes["reviewer"] = r
	p, err := Evaluate(c, w)
	if err != nil || p.Requested.MaxUSD != "11088000000000.000000" || p.Requested.EstimatedUSD != p.Requested.MaxUSD || p.Requested.OverBudgetUSD != "11087999976000.000000" || p.Requested.Fits {
		t.Fatal(p, err)
	}
	r.InputRate = 1
	r.OutputRate = 1
	c.Workspaces[0].Routes["reviewer"] = r
	w.Roles["reviewer"] = Load{7, 1, 1}
	w.Minutes = 2
	p, err = Evaluate(c, w)
	if err != nil || !p.Requested.Fits || p.Reduced != nil || p.Requested.EstimatedUSD != "0.000014" || p.Requested.MaxUSD != "0.000042" || len(p.Requested.Gates) != 0 {
		t.Fatal(p, err)
	}
}
func TestReducedPlanMatchesExhaustiveSearch(t *testing.T) {
	c, w := example(t)
	ws := &c.Workspaces[0]
	rng := rand.New(rand.NewPCG(113, 406))
	for range 150 {
		w.Minutes = 1 + rng.IntN(10)
		total := 0
		for role := range w.Roles {
			n := rng.IntN(35) + 1
			total += n
			w.Roles[role] = Load{n, 1000, 500}
		}
		w.Budget = 1 + rng.Int64N(26000*int64(w.Minutes)*int64(total))
		ws.Policy.MaxWorkers = 1 + rng.IntN(total)
		p, err := Evaluate(c, w)
		if err != nil {
			t.Fatal(err)
		}
		var expected map[string]int
		for i := 1; i <= total; i++ {
			count := 0
			roles := map[string]int{}
			for role, load := range w.Roles {
				roles[role] = max(1, load.Workers*i/total)
				count += roles[role]
			}
			if count <= ws.Policy.MaxWorkers && 26000*int64(count*w.Minutes) <= w.Budget {
				expected = roles
			}
		}
		var got map[string]int
		if p.Requested.Fits {
			got = p.Requested.ByRole
		} else if p.Reduced != nil {
			got = p.Reduced.ByRole
		}
		if !reflect.DeepEqual(got, expected) {
			t.Fatal(got, expected)
		}
	}
}
func TestRejectInvalidWorkloads(t *testing.T) {
	c, w := example(t)
	for _, change := range []func(*Workload){
		func(w *Workload) { w.Minutes = 0 }, func(w *Workload) { w.Minutes = 1441 }, func(w *Workload) { w.Space = "outside" },
		func(w *Workload) { w.Budget = -1 }, func(w *Workload) { w.Roles = nil },
		func(w *Workload) { w.Roles = map[string]Load{"planner": {5, 1, 1}} },
		func(w *Workload) { w.Roles = map[string]Load{"analyst": {35001, 1, 1}} },
		func(w *Workload) { w.Roles = map[string]Load{"reviewer": {1, 8001, 1}} },
		func(w *Workload) { w.Roles = map[string]Load{"researcher": {1, 1, 1001}} },
	} {
		v := w
		change(&v)
		if _, err := Evaluate(c, v); err == nil {
			t.Fatal(v)
		}
	}
}
