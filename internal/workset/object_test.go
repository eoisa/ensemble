package workset

import (
	"bytes"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/project"
)

func TestObjectDelivery(t *testing.T) {
	raw, err := os.ReadFile("../../examples/signup.json")
	if err != nil {
		t.Fatal(err)
	}
	var s project.Submission
	if err = json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	s.Base = "local"
	suite := s.Checks
	d := Definition{Snapshot: s.Snapshot, Path: suite.Path, Function: suite.Function,
		Provenance: "Synthetic signup events", Authorized: true, Jobs: 1, Cases: 2, ObjectFields: suite.ObjectFields}
	yes := project.Scalar{Value: true}
	no := project.Scalar{Value: false}
	allow := []project.Scalar{yes, {Value: int64(32)}, {Value: int64(32)}}
	deny := []project.Scalar{yes, {Value: int64(31)}, {Value: int64(32)}}
	explicit := func() (*Prepared, error) {
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		if err := enc.Encode(d); err != nil {
			return nil, err
		}
		if err := enc.Encode(Group{Cases: []project.FunctionCase{{Args: allow, Expect: yes}, {Args: deny, Expect: no}}}); err != nil {
			return nil, err
		}
		return Parse(&buf)
	}
	verify := func(p *Prepared, err error) {
		t.Helper()
		if err != nil || !p.Manifest().ObjectInput {
			t.Fatal("missing calling convention", err)
		}
		if err = p.CheckTemplate(s.Snapshot, suite, nil); err != nil {
			t.Fatal(err)
		}
		for _, fields := range [][]string{nil, {"verified", "required", "completed"}} {
			modified := *suite
			modified.ObjectFields = fields
			if err = p.CheckTemplate(s.Snapshot, &modified, nil); err == nil {
				t.Fatal("wrong calling convention")
			}
		}
		candidate := p.Source()
		candidate.Files[d.Path] = strings.Replace(candidate.Files[d.Path], " > ", " >= ", 1)
		updated, err := p.Substitute(candidate)
		if err != nil || !updated.Manifest().ObjectInput {
			t.Fatal("lost calling convention", err)
		}
		check := func(c *project.FunctionChecks) error {
			if !slices.Equal(c.ObjectFields, suite.ObjectFields) {
				t.Fatal(c.ObjectFields)
			}
			c.ObjectFields[0] = "changed"
			return nil
		}
		if updated.Manifest().Matrix == "" {
			for range 2 {
				c, err := updated.Checks(1)
				if err != nil {
					t.Fatal(err)
				}
				_ = check(c)
			}
		} else {
			table, err := updated.Matrix().Compile(updated.Manifest())
			if err != nil {
				t.Fatal(err)
			}
			e, ok := updated.Entry(1)
			if !ok {
				t.Fatal("no entry")
			}
			for range 2 {
				if err = table.Walk(e, check); err != nil {
					t.Fatal(err)
				}
			}
			changed := updated.Manifest()
			changed.ObjectInput = false
			if _, err = updated.Matrix().Compile(changed); err == nil {
				t.Fatal("accepted inconsistent manifest")
			}
		}
	}
	verify(explicit())
	d.ObjectFields = []string{"a", "b", "constructor"}
	if _, err = explicit(); err == nil {
		t.Fatal("accepted special key")
	}
	d.Cases = 8
	d.Matrix = &Matrix{ObjectInput: true,
		Axes:  []Axis{{Name: "verified", Values: []project.Scalar{no, yes}}, {Name: "completed", Range: []int64{31, 32}}, {Name: "required", Range: []int64{32, 33}}},
		AnyOf: [][]Condition{{{Left: "verified", Op: "eq", Value: &yes}, {Left: "completed", Op: "ge", Right: "required"}}},
		Allow: allow, Deny: deny, JobSeconds: 45}
	if _, err = parseTable(d); err == nil {
		t.Fatal("accepted two input definitions")
	}
	d.ObjectFields = nil
	verify(parseTable(d))
	d.Matrix.Axes[0].Name = "__proto__"
	d.Matrix.AnyOf[0][0].Left = "__proto__"
	if _, err = parseTable(d); err == nil {
		t.Fatal("accepted special axis")
	}
}
