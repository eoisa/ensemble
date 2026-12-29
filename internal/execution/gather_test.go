package execution

import (
	"fmt"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/eoisa/isa-harness/internal/core"
)

func TestGatheringBounds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var c collector
		var wg sync.WaitGroup
		var mu sync.Mutex
		seen := map[string]bool{}
		for i := range 567 {
			wg.Go(func() {
				k := gatherKey{
					scope:      core.Scope{Tenant: fmt.Sprint(i % 2), Space: "shared"},
					mission:    fmt.Sprint(i % 3),
					generation: i % 5, reporting: i%2 == 0,
				}
				id := fmt.Sprint(i)
				j := core.Job{Scope: k.scope, Mission: core.Mission{ID: k.mission, Generation: k.generation}, Task: core.Task{ID: id}}
				var r *core.Outcome
				if k.reporting {
					r = &core.Outcome{Reference: id}
				}
				group, first := c.join(k, j, r)
				if first {
					c.seal(k, group)
					mu.Lock()
					defer mu.Unlock()
					defer close(group.done)
					n := len(group.jobs)
					if n < 1 || n > core.MaxBatch || k.reporting && len(group.outcomes) != n || !k.reporting && len(group.outcomes) != 0 {
						t.Error("wrong group shape")
					}
					for i, j := range group.jobs {
						if j.Scope != k.scope || j.Mission.ID != k.mission || j.Mission.Generation != k.generation || seen[j.Task.ID] || k.reporting && group.outcomes[i].Reference != j.Task.ID {
							t.Error("mixed identities")
						}
						seen[j.Task.ID] = true
					}
				} else {
					<-group.done
				}
			})
		}
		wg.Wait()
		if len(c.groups) != 0 || len(seen) != 567 {
			t.Fatal("dropped jobs or leaked groups")
		}
	})
}
