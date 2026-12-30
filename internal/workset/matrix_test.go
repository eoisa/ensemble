package workset

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/project"
)

func matrixSample(t *testing.T) Definition {
	t.Helper()
	var d Definition
	data, err := os.ReadFile("../../web/public/invitation-matrix.ndjson")
	if err != nil || json.Unmarshal(data, &d) != nil {
		t.Fatal("matrix sample", err)
	}
	return d
}
func parseTable(d Definition) (*Prepared, error) {
	data, err := json.Marshal(d)
	if err != nil {
		return nil, err
	}
	return Parse(bytes.NewReader(data))
}
func TestMatrixProduct(t *testing.T) {
	for _, jobs := range []int{1, 2, 4, 5, 15, 16, 17, 31, 42, 110, 207, 768} {
		d := matrixSample(t)
		d.Jobs = jobs
		s, err := parseTable(d)
		if err != nil {
			t.Fatal(err)
		}
		m := s.Manifest()
		x, err := s.Matrix().Compile(m)
		if err != nil {
			t.Fatal(err)
		}
		// These maps are private copies; editing the imported request or a
		// returned instance must not change a subsequent worker's assignment.
		mut := s.Matrix()
		mut.Axes[0].Values[0] = project.Scalar{Value: "blocked"}
		if _, err := mut.Compile(m); err == nil {
			t.Fatal("altered axes")
		}
		seen := map[string]bool{}
		yes, expectedErrors := 0, 0
		next := 0
		for i := 1; i <= jobs; i++ {
			e, ok := s.Entry(i)
			if !ok || !m.Accepts(e) || e.Count < 2 || e.Count > m.MaxPerJob() {
				t.Fatal("invalid job", i)
			}
			shard, ok := m.Shard(i)
			if !ok || shard.First != next || shard.Entry() != e {
				t.Fatal("missing range", i)
			}
			next += e.Count
			if _, err := s.Checks(i); err == nil {
				t.Fatal("bypassed paging")
			}
			count := 0
			err = x.Walk(e, func(page *project.FunctionChecks) error {
				b, err := json.Marshal(page)
				if err != nil || len(b) > 64<<10 || len(page.Cases) > 96 || len(page.Cases) < 2 {
					t.Fatal("unbounded matrix page")
				}
				for _, c := range page.Cases {
					raw, _ := json.Marshal(c.Args)
					if seen[string(raw)] {
						t.Fatal("duplicate case")
					}
					seen[string(raw)] = true
					a := c.Args
					eligible := a[0].Value == "active" && a[1].Value == true && a[2].Value.(int64) < a[3].Value.(int64)
					expected := eligible && a[4].Value.(int64) < a[5].Value.(int64)
					if c.Expect.Value != expected {
						t.Fatal("incorrect oracle", string(raw))
					}
					if expected {
						yes++
					}
					if eligible && a[4].Value == a[5].Value {
						expectedErrors++
					}
					count++
				}
				return nil
			})
			if err != nil || count != e.Count {
				t.Fatal("job count", i, count, e.Count, err)
			}
			e.Number++
			if err = x.Walk(e, func(*project.FunctionChecks) error { t.Fatal("switched job"); return nil }); err == nil {
				t.Fatal("switched hash")
			}
		}
		if len(seen) != 1536 || next != 1536 || yes != 100 || expectedErrors != 30 {
			t.Fatal(len(seen), next, yes, expectedErrors)
		}
	}
}
func TestMatrixInvalid(t *testing.T) {
	mutators := map[string]func(*Definition){
		"no scope":     func(d *Definition) { d.Authorized = false },
		"wrong count":  func(d *Definition) { d.Cases++ },
		"groups":       func(d *Definition) { d.Jobs = d.Cases },
		"retries":      func(d *Definition) { d.Matrix.Retries = d.Jobs + 1 },
		"duration":     func(d *Definition) { d.Matrix.JobSeconds = 3601 },
		"range":        func(d *Definition) { d.Matrix.Axes[2].Range = []int64{0, 99999999999} },
		"duplicate":    func(d *Definition) { d.Matrix.Axes[0].Values[1] = d.Matrix.Axes[0].Values[0] },
		"mixed":        func(d *Definition) { d.Matrix.Axes[0].Values[1] = project.Scalar{Value: true} },
		"overload":     func(d *Definition) { d.Matrix.Axes[0].Range = []int64{1, 3} },
		"name":         func(d *Definition) { d.Matrix.Axes[0].Name = d.Matrix.Axes[2].Name },
		"positive":     func(d *Definition) { d.Matrix.Allow = d.Matrix.Deny },
		"negative":     func(d *Definition) { d.Matrix.Deny = d.Matrix.Allow },
		"domain":       func(d *Definition) { d.Matrix.Allow[2] = project.Scalar{Value: int64(-1)} },
		"missing":      func(d *Definition) { d.Matrix.AnyOf[0][1].Value = nil },
		"ambiguous":    func(d *Definition) { d.Matrix.AnyOf[0][1].Right = "status" },
		"self":         func(d *Definition) { d.Matrix.AnyOf[0][3].Right = "used" },
		"incompatible": func(d *Definition) { d.Matrix.AnyOf[0][3].Right = "status" },
		"order":        func(d *Definition) { d.Matrix.AnyOf[0][1].Op = "lt" },
		"unnamed":      func(d *Definition) { d.Matrix.AnyOf[0][2].Left = "other" },
		"unused":       func(d *Definition) { d.Matrix.AnyOf[0] = d.Matrix.AnyOf[0][1:] },
		"operation":    func(d *Definition) { d.Matrix.AnyOf[0][3].Op = "run" },
		"source":       func(d *Definition) { d.Function = "absent" },
	}
	for name, change := range mutators {
		t.Run(name, func(t *testing.T) {
			d := matrixSample(t)
			change(&d)
			if _, err := parseTable(d); err == nil {
				t.Fatal("invalid matrix accepted")
			}
		})
	}
	data, _ := json.Marshal(matrixSample(t))
	for _, suffix := range []string{"\n{}", "\n\n", " {}"} {
		if _, err := Parse(strings.NewReader(string(data) + suffix)); err == nil {
			t.Fatal("extra data")
		}
	}
}
func TestLargestMatrixRanges(t *testing.T) {
	d := matrixSample(t)
	if strconv.IntSize != 64 {
		t.Skip("matrices require 64-bit range arithmetic")
	}
	jobs := MaxJobs
	d.Cases = jobs * MaxMatrixBatch
	d.Jobs = MaxJobs
	d.Matrix = &Matrix{JobSeconds: 3600, Retries: 1000, Axes: []Axis{{Name: "requested", Range: []int64{0, 349999}}, {Name: "available", Range: []int64{1, 400000}}},
		AnyOf: [][]Condition{{{Left: "requested", Op: "le", Right: "available"}}}, Allow: []project.Scalar{{Value: int64(1)}, {Value: int64(1)}}, Deny: []project.Scalar{{Value: int64(2)}, {Value: int64(1)}}}
	d.Files[d.Path] = "function mayJoin(requested,available) {return requested<=available;}"
	s, err := parseTable(d)
	if err != nil {
		t.Fatal(err)
	}
	m := s.Manifest()
	total := 0
	for n := 1; n <= MaxJobs; n++ {
		entry, ok := s.Entry(n)
		shard, accepted := m.Shard(n)
		if !ok || !accepted || !m.Accepts(entry) || entry.Count != MaxMatrixBatch || shard.First != total {
			t.Fatal("overflow at", n)
		}
		total += entry.Count
	}
	if total != d.Cases {
		t.Fatal("missing assignments", total)
	}
	limits := MatrixLimits{Cases: d.Cases, JobSeconds: d.Matrix.JobSeconds, WorkerSeconds: (d.Jobs + d.Matrix.Retries) * d.Matrix.JobSeconds}
	if !limits.Permits(m) {
		t.Fatal("refused exact limit")
	}
	limits.WorkerSeconds--
	if limits.Permits(m) {
		t.Fatal("unbudgeted retry")
	}
}

func TestPageBoundaries(t *testing.T) {
	for _, n := range []int{2, 3, 95, 96, 97, 190, 191, 192, 193, 500, 1048576, MaxMatrixBatch} {
		pages := (n + 95) / 96
		e := Entry{Count: n}
		next := 1
		for k := range n + 1 {
			expected := next < pages && k == next*n/pages
			if e.PageBoundary(k) != expected {
				t.Fatal(n, k)
			}
			if expected {
				next++
			}
		}
	}
}

func TestStreamingPolicyPage(t *testing.T) {
	raw, err := os.ReadFile("../../web/public/private-policy.ndjson")
	var d Definition
	if err != nil || json.Unmarshal(raw, &d) != nil {
		t.Fatal("private policy", err)
	}
	for _, jobs := range []int{1, 2, 7, 23, 42, 43, 51, 100} {
		d.Jobs = jobs
		set, err := parseTable(d)
		if err != nil {
			t.Fatal(err)
		}
		table, err := set.Matrix().Compile(set.Manifest())
		if err != nil {
			t.Fatal(err)
		}
		for i := 1; i <= jobs; i++ {
			entry, ok := set.Entry(i)
			if !ok {
				t.Fatal("missing entry")
			}
			var pages []*project.FunctionChecks
			if err = table.Walk(entry, func(c *project.FunctionChecks) error { pages = append(pages, c); return nil }); err != nil {
				t.Fatal(err)
			}
			walked := 0
			err = table.WalkPolicy(entry, func(p *PolicyPage) error {
				if len(pages) == 0 || p.Remaining() != len(pages[0].Cases) {
					t.Fatal("page length")
				}
				for _, expected := range pages[0].Cases {
					args, want, more := p.Next()
					if !more || want != expected.Expect.Value || !reflect.DeepEqual(args, expected.Args) {
						t.Fatal("different decision", jobs, i, walked)
					}
					walked++
				}
				if _, _, more := p.Next(); more || p.Remaining() != 0 {
					t.Fatal("crossed page boundary")
				}
				if walked < entry.Count && !entry.PageBoundary(walked) {
					t.Fatal("unreportable count", walked)
				}
				pages = pages[1:]
				return nil
			})
			if err != nil || len(pages) != 0 || walked != entry.Count {
				t.Fatal("missing combination", err)
			}
			if err = table.WalkPolicy(entry, func(*PolicyPage) error { return nil }); err == nil {
				t.Fatal("accepted unfinished page")
			}
			stop := errors.New("stop")
			if err = table.WalkPolicy(entry, func(*PolicyPage) error { return stop }); !errors.Is(err, stop) {
				t.Fatal("lost early termination")
			}
			entry.Count++
			if err = table.WalkPolicy(entry, func(*PolicyPage) error { t.Fatal("accepted unbound entry"); return nil }); err == nil {
				t.Fatal("unbound entry")
			}
		}
	}
	set, err := parseTable(matrixSample(t))
	if err != nil {
		t.Fatal(err)
	}
	table, err := set.Matrix().Compile(set.Manifest())
	if err != nil {
		t.Fatal(err)
	}
	entry, _ := set.Entry(1)
	if err := table.WalkPolicy(entry, func(*PolicyPage) error { t.Fatal("wrong engine"); return nil }); err == nil {
		t.Fatal("non-policy engine")
	}
}
