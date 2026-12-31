package policy

import (
	"fmt"
	"sync"
	"testing"

	"github.com/eoisa/isa-harness/internal/project"
)

var accessNames = []string{"role", "participant", "purpose", "enabled", "sameScope", "now", "sessionEnd", "grantEnd"}

const accessRule = "enabled && sameScope && role != 0 && now < sessionEnd && (participant || (purpose && (role == 3 || (role == 2 && now < grantEnd))))"

func accessRow(n int) []project.Scalar {
	return []project.Scalar{
		{Value: int64(n & 3)}, {Value: n&4 != 0}, {Value: n&8 != 0},
		{Value: n&16 != 0}, {Value: n&32 != 0}, {Value: int64(n>>6)%10 + 4096},
		{Value: int64(n/640)%10 + 4096}, {Value: int64(n/6400)%10 + 4096},
	}
}

func TestIndependentBindings(t *testing.T) {
	p, err := Compile(accessRule, accessNames, accessRow(0))
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for part := range 8 {
		wg.Go(func() {
			j := p.Start()
			for n := part; n < 64000; n += 8 {
				args := accessRow(n)
				params := make(map[string]any, len(accessNames))
				for k, v := range args {
					params[accessNames[k]] = v.Value
				}
				v, _, err := p.program.Eval(params)
				if err != nil {
					t.Errorf("reference %d: %v", n, err)
					return
				}
				got, err := j.Decide(args)
				if err != nil || v.Value() != got {
					t.Errorf("comparison %d: %v vs %v, %v", n, v, got, err)
					return
				}
			}
		})
	}
	wg.Wait()
	j := p.Start()
	for i := range accessNames {
		bad := accessRow(0)
		// Mismatched input must fail even if lazy evaluation would skip it.
		if _, ok := bad[i].Value.(bool); ok {
			bad[i].Value = int64(0)
		} else {
			bad[i].Value = false
		}
		if _, err := j.Decide(bad); err != ErrEvaluation {
			t.Errorf("bad type for %s: %v", accessNames[i], err)
		}
	}
	if _, err := j.Decide(accessRow(0)[:7]); err != ErrEvaluation {
		t.Error("short row")
	}
	if _, err := j.Decide(accessRow(0)); err != nil {
		t.Error(err)
	}
}

func BenchmarkAccessDecision(b *testing.B) {
	p, err := Compile(accessRule, accessNames, accessRow(0))
	if err != nil {
		b.Fatal(err)
	}
	// Advance the clock fields across comparisons and include both fast
	// denials and longer decisions requiring a reviewer's expiry time.
	rows := make([][]project.Scalar, 1024)
	for i := range rows {
		rows[i] = accessRow((i * 1777) % 64000)
	}
	for _, jobs := range []int{1, 1400} {
		b.Run(fmt.Sprintf("%d", jobs), func(b *testing.B) {
			pool := make([]*Job, jobs)
			for i := range pool {
				pool[i] = p.Start()
			}
			b.ReportAllocs()
			n := 0
			for b.Loop() {
				if _, err := pool[(n/8)%jobs].Decide(rows[n%len(rows)]); err != nil {
					b.Fatal(err)
				}
				n++
			}
		})
	}
}
