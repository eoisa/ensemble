package workset

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

func clockTable(t testing.TB, ticks, jobs int) *Table {
	t.Helper()
	raw, err := os.ReadFile("../../web/public/private-policy.ndjson")
	var d Definition
	if err != nil || json.Unmarshal(raw, &d) != nil {
		t.Fatal("read policy", err)
	}
	for _, a := range d.Matrix.Axes[5:] {
		a.Range[1] = int64(ticks)
	}
	d.Jobs, d.Cases = jobs, 64*ticks*ticks*ticks
	set, err := parseTable(d)
	if err != nil {
		t.Fatal(err)
	}
	table, err := set.Matrix().Compile(set.Manifest())
	if err != nil {
		t.Fatal(err)
	}
	return table
}

// Check the start, inner clocks, carry boundaries and final assignment
// on a table large enough to expose accidental truncation to 32 bits.
func TestClockCursor(t *testing.T) {
	table := clockTable(t, 912, 30000)
	for _, id := range []int{1, 2, 161, 3107, 17981, 23000, 30000} {
		shard, ok := table.manifest.Shard(id)
		if !ok {
			t.Fatal(id)
		}
		entry := shard.Entry()
		walked := 0
		err := table.WalkPolicy(entry, func(p *PolicyPage) error {
			for p.Remaining() > 0 {
				args, want, more := p.Next()
				if !more {
					t.Fatal("unexpected end")
				}
				if walked < 98 || walked%197 == 0 || walked > entry.Count-99 {
					expected := slices.Clone(args)
					reference := table.combination(shard.First+walked, expected)
					if !slices.Equal(args, expected) || want != reference {
						t.Fatal("different combination", id, walked)
					}
				}
				// A reference retained by the consumer must never change
				// the stream of inputs used for later decisions.
				args[len(args)-1].Value = nil
				walked++
			}
			return nil
		})
		if err != nil || walked != entry.Count {
			t.Fatal(id, walked, err)
		}
	}
}

func BenchmarkPolicyCursor(b *testing.B) {
	table := clockTable(b, 912, 30000)
	shard, _ := table.manifest.Shard(17981)
	entry := shard.Entry()
	b.ReportAllocs()
	for b.Loop() {
		calls := 0
		err := table.WalkPolicy(entry, func(p *PolicyPage) error {
			for p.Remaining() > 0 {
				if _, _, ok := p.Next(); !ok {
					b.Fatal("incomplete page")
				}
				calls++
			}
			return nil
		})
		if err != nil || calls != entry.Count {
			b.Fatal("incomplete", err)
		}
	}
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*entry.Count), "ns/row")
}
