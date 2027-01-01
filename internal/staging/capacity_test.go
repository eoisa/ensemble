package staging

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/workset"
)

func lossProfile(t *testing.T) (*config.Config, Plan, *workset.Prepared) {
	t.Helper()
	c, p := example(t)
	w := &c.Workspaces[0]
	w.Sandbox, w.Routes = nil, nil
	w.Policy.MaxWorkers, w.Policy.AllowLarge = 26000, true
	w.Evaluator = &config.Evaluator{Engine: workset.PolicyEngine, Digest: strings.Repeat("c", 64), Matrix: &workset.MatrixLimits{Cases: 64 * 912 * 912 * 912, JobSeconds: 3600, WorkerSeconds: (33600 + 1000) * 3600}}
	p.Providers = nil
	p.CheckersClaim = ""
	p.Workers.Replicas, p.Workers.Slots, p.Workers.MatrixThreads = 20, 1300, 1
	p.Database.Connections = p.API.Connections*p.API.Replicas + 52*p.Workers.Connections
	data, err := os.ReadFile("../../web/public/private-policy.ndjson")
	if err != nil {
		t.Fatal(err)
	}
	var spec map[string]any
	if err = json.Unmarshal(data, &spec); err != nil {
		t.Fatal(err)
	}
	spec["cases"], spec["jobs"] = 64*912*912*912, 33600
	matrix := spec["matrix"].(map[string]any)
	matrix["retries"], matrix["jobSeconds"] = 1000, 3600
	for _, axis := range matrix["axes"].([]any)[5:] {
		axis.(map[string]any)["range"] = []int{1, 912}
	}
	body, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	set, err := workset.Parse(bytes.NewReader(append(body, '\n')))
	if err != nil {
		t.Fatal(err)
	}
	return c, p, set
}

func TestStageCapacity(t *testing.T) {
	c, p, set := lossProfile(t)
	original := p
	none, err := CheckCapacity(c, p, set, 25000, 0)
	if err != nil || len(none.Findings) != 0 || none.Current.Remaining != 26000 || none.Alternative != nil || none.WorkerSeconds != 124560000 {
		t.Fatal(none, err)
	}
	one, err := CheckCapacity(c, p, set, 24000, 1)
	if err != nil || !slices.Equal(one.Findings, []string{"retry_allowance"}) || one.Current.Interrupted != 1300 || one.Current.Remaining != 24700 ||
		one.Alternative == nil || one.Alternative.Replicas != 25 || one.Alternative.Slots != 1000 {
		t.Fatal(one, err)
	}
	two, err := CheckCapacity(c, p, set, 25000, 2)
	if err != nil || !slices.Equal(two.Findings, []string{"worker_loss", "retry_allowance"}) || two.Source != set.Manifest().Digest ||
		two.Current.Remaining != 23400 || two.Alternative == nil || two.Alternative.Total.Connections != int64(p.Database.Connections) ||
		two.Alternative.Replicas != 52 || two.Alternative.Slots != 500 || two.Alternative.Remaining != 25000 || two.Alternative.Interrupted != 1000 ||
		two.Alternative.Total.CPU != int64(p.API.Replicas*p.API.CPU+52*p.Workers.CPU) || !reflect.DeepEqual(p, original) {
		t.Fatal(two, two.Alternative, err)
	}
	alt := p
	alt.Workers.Replicas, alt.Workers.Slots = two.Alternative.Replicas, two.Alternative.Slots
	verified, err := CheckCapacity(c, alt, set, 25000, 2)
	if err != nil || verified.Current != *two.Alternative || len(verified.Findings) != 0 || verified.Alternative != nil {
		t.Fatal(verified, err)
	}
	_ = manifest(t, c, alt)
	p.Database.Connections--
	tight, err := CheckCapacity(c, p, set, 25000, 2)
	if err != nil || len(tight.Findings) != 2 || tight.Alternative != nil {
		t.Fatal(tight, err)
	}
}

func TestStageCapacityChecksBounds(t *testing.T) {
	c, p, set := lossProfile(t)
	w := &c.Workspaces[0]
	w.Policy.AllowLarge = false
	small, err := CheckCapacity(c, p, set, 25000, 2)
	if err != nil || !slices.Contains(small.Findings, "mission_limit") || small.Alternative != nil || small.Current.Busy != 1000 || small.Current.Remaining != 0 {
		t.Fatal(small, err)
	}
	w.Policy.MaxWorkers, w.Policy.AllowLarge = 35000, true
	p.Workers.Replicas, p.Workers.Slots = 35, 1000
	for _, test := range []struct {
		target int
		want   string
	}{{34000, "too_few_jobs"}, {33000, "worker_loss"}} {
		check, err := CheckCapacity(c, p, set, test.target, 1)
		if err != nil || check.Current.Busy != 33600 || check.Current.Remaining != 32600 || !slices.Contains(check.Findings, test.want) {
			t.Fatal(test, check, err)
		}
	}
	for _, args := range [][2]int{{0, 1}, {35001, 1}, {1, -1}, {1, 36}} {
		if _, err := CheckCapacity(c, p, set, args[0], args[1]); err == nil {
			t.Fatal("invalid loss scenario", args)
		}
	}
	if _, err := CheckCapacity(c, p, nil, 1, 1); err == nil {
		t.Fatal("missing matrix")
	}
	w.Evaluator.Matrix.WorkerSeconds--
	if _, err := CheckCapacity(c, p, set, 1, 1); err == nil {
		t.Fatal("excessive matrix")
	}
	w.Evaluator.Matrix.WorkerSeconds++
	p.Tenant = "other"
	if _, err := CheckCapacity(c, p, set, 1, 1); err == nil {
		t.Fatal("mixed workspace")
	}
}

// Independently enumerate small deployments in preference order. Include
// the case where some worker slots stay idle because the input is too small.
func TestStageCapacityAlternative(t *testing.T) {
	p := Plan{Workers: Pool{Slots: 6, Connections: 3}, API: Pool{Replicas: 2, Connections: 2}, Publisher: &Pool{Replicas: 1, Connections: 4, Slots: 2}}
	count := 0
	for _, jobs := range []int{2, 7, 10, 16, 30} {
		for _, limit := range []int{5, 12, 16} {
			for target := 1; target <= limit; target++ {
				for loss := 0; loss <= 3; loss++ {
					for retries := 0; retries <= min(6, jobs); retries++ {
						for _, db := range []int{10, 15, 20, 60} {
							r := CapacityCheck{Jobs: jobs, Limit: limit, Target: target, Loss: loss, Retries: retries, DatabaseLimit: db}
							wantReplicas, wantSlots := 0, 0
							for replicas := 1; replicas <= limit && wantReplicas == 0; replicas++ {
								for slots := 1; slots <= 6; slots++ {
									if replicas*slots > limit || replicas*3+8 > db {
										continue
									}
									busy := min(jobs, replicas*slots)
									interrupted := min(busy, loss*slots)
									if interrupted <= retries && busy-interrupted >= target {
										wantReplicas, wantSlots = replicas, slots
										break
									}
								}
							}
							got, ok := r.alternative(p)
							if ok != (wantReplicas != 0) || got.Workers.Replicas != wantReplicas || got.Workers.Slots != wantSlots {
								t.Fatalf("case %+v got %d × %d want %d × %d", r, got.Workers.Replicas, got.Workers.Slots, wantReplicas, wantSlots)
							}
							count++
						}
					}
				}
			}
		}
	}
	t.Logf("%d combinations", count)
}
