package workset

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/eoisa/ensemble/internal/project"
)

// Matrix is an exhaustive, finite product of independent argument domains.
// Each tuple has exactly one expected Boolean result. The host expands a
// page at a time. Neither model instructions nor guest code choose a grade.
const PolicyEngine = "cel-v1"

type Matrix struct {
	ObjectInput bool             `json:"objectInput,omitempty"`
	Engine      string           `json:"engine,omitempty"`
	Retries     int              `json:"retries,omitempty"`
	Axes        []Axis           `json:"axes"`
	AnyOf       [][]Condition    `json:"anyOf"`
	Allow       []project.Scalar `json:"allow"`
	Deny        []project.Scalar `json:"deny"`
	JobSeconds  int              `json:"jobSeconds"`
}
type Axis struct {
	Name   string           `json:"name"`
	Range  []int64          `json:"range,omitempty"`
	Values []project.Scalar `json:"values,omitempty"`
}
type Condition struct {
	Left  string          `json:"left"`
	Op    string          `json:"op"`
	Right string          `json:"right,omitempty"`
	Value *project.Scalar `json:"value,omitempty"`
}

const (
	MaxMatrixBatch = 4_000_000
	MaxJobSeconds  = 3600
	MaxRetries     = 1000
)

// Limits are an operator ceiling for a single invocation. The slot figure
// covers a complete pass and the explicit retry allowance. Workspace
// limits still apply to every attempt, including recovered work.
type MatrixLimits struct {
	Cases         int `json:"cases"`
	JobSeconds    int `json:"jobSeconds"`
	WorkerSeconds int `json:"workerSeconds"`
}

func (l MatrixLimits) Valid() bool {
	return strconv.IntSize == 64 && l.Cases >= 2 && int64(l.Cases) <= int64(MaxMatrixBatch)*MaxJobs && l.JobSeconds > 0 && l.JobSeconds <= MaxJobSeconds && l.WorkerSeconds >= l.JobSeconds && l.WorkerSeconds <= (MaxJobs+MaxRetries)*l.JobSeconds
}
func (l MatrixLimits) Permits(m Manifest) bool {
	if !m.ValidSize() {
		return false
	}
	if m.Matrix == "" {
		return true
	}
	return l.Valid() && m.JobSeconds <= l.JobSeconds && m.Cases <= l.Cases && (m.Jobs+m.Retries)*m.JobSeconds <= l.WorkerSeconds
}
func (m Manifest) ValidSize() bool {
	if m.HelperCount < 0 || m.HelperCount > 3 || m.Matrix != "" && m.HelperCount != 0 {
		return false
	}
	if m.Engine != "" && (m.ObjectInput || m.Engine != PolicyEngine || m.Matrix == "" || !strings.HasSuffix(m.Path, ".cel") || m.Function != "allow") {
		return false
	}
	if m.Jobs < 1 || m.Jobs > MaxJobs || m.Cases < 2*m.Jobs {
		return false
	}
	if m.Matrix == "" {
		return m.Retries == 0 && m.JobSeconds == 0 && m.Cases <= 96*m.Jobs && m.Cases <= MaxCases
	}
	// Range products go up to 4.9e15. Refuse compact matrices on 32-bit builds.
	return strconv.IntSize == 64 && m.Retries >= 0 && m.Retries <= min(m.Jobs, MaxRetries) && Fingerprint(m.Matrix) && m.JobSeconds > 0 && m.JobSeconds <= MaxJobSeconds && int64(m.Cases) <= int64(m.Jobs)*MaxMatrixBatch
}
func (m Manifest) MaxPerJob() int {
	if m.Matrix == "" {
		return 96
	}
	if !m.ValidSize() {
		return 0
	}
	return 1 + (m.Cases-1)/m.Jobs
}

// Each entry commits a half-open range in canonical mixed-radix order.
type MatrixShard struct {
	Matrix string `json:"matrix"`
	Number int    `json:"number"`
	First  int    `json:"first"`
	Count  int    `json:"count"`
}

func (m Manifest) Shard(n int) (MatrixShard, bool) {
	if m.Matrix == "" || !m.ValidSize() || n < 1 || n > m.Jobs {
		return MatrixShard{}, false
	}
	first := (n - 1) * m.Cases / m.Jobs
	return MatrixShard{m.Matrix, n, first, n*m.Cases/m.Jobs - first}, true
}
func (s MatrixShard) Entry() Entry {
	data, _ := json.Marshal(s)
	return Entry{Number: s.Number, Count: s.Count, Digest: checksum(data)}
}
func checksum(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

var axisName = regexp.MustCompile("^[A-Za-z][A-Za-z0-9_]{0,47}$")

func (a Axis) size() int {
	if len(a.Range) == 2 {
		return int(a.Range[1] - a.Range[0] + 1)
	}
	return len(a.Values)
}
func (a Axis) at(i int) project.Scalar {
	if len(a.Range) > 0 {
		return project.Scalar{Value: a.Range[0] + int64(i)}
	}
	return a.Values[i]
}
func (a Axis) contains(v project.Scalar) bool {
	if len(a.Range) > 0 {
		x, ok := v.Value.(int64)
		return ok && x >= a.Range[0] && x <= a.Range[1]
	}
	for _, choice := range a.Values {
		if v == choice {
			return true
		}
	}
	return false
}
func scalarKind(v project.Scalar) byte {
	switch v.Value.(type) {
	case bool:
		return 'b'
	case int64:
		return 'i'
	case string:
		return 's'
	}
	return 0
}
func (a Axis) valid() bool {
	if !axisName.MatchString(a.Name) {
		return false
	}
	if a.Range != nil {
		return a.Values == nil && len(a.Range) == 2 && a.Range[0] >= -1_000_000_000 && a.Range[1] <= 1_000_000_000 && a.Range[1] > a.Range[0] && a.Range[1]-a.Range[0] < 10_000_000
	}
	if len(a.Values) < 2 || len(a.Values) > 128 {
		return false
	}
	seen := map[project.Scalar]bool{}
	for _, v := range a.Values {
		b, err := json.Marshal(v)
		if err != nil || len(b) > 48 || scalarKind(v) != scalarKind(a.Values[0]) || seen[v] {
			return false
		}
		seen[v] = true
	}
	return true
}

type predicate struct {
	left, right int
	op          string
	value       project.Scalar
}

func (t predicate) match(args []project.Scalar) bool {
	a, b := args[t.left], t.value
	if t.right >= 0 {
		b = args[t.right]
	}
	switch t.op {
	case "eq":
		return a == b
	case "ne":
		return a != b
	case "lt":
		return a.Value.(int64) < b.Value.(int64)
	case "le":
		return a.Value.(int64) <= b.Value.(int64)
	case "gt":
		return a.Value.(int64) > b.Value.(int64)
	case "ge":
		return a.Value.(int64) >= b.Value.(int64)
	}
	return false
}

type Table struct {
	spec     Matrix
	manifest Manifest
	rules    [][]predicate
}

func (t *Table) answer(args []project.Scalar) bool {
	for _, group := range t.rules {
		ok := true
		for _, test := range group {
			if !test.match(args) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// Each JavaScript object argument has one own property per axis,
// in the exact order used to enumerate the finite input space.
func (m *Matrix) objectFields() []string {
	if m == nil || !m.ObjectInput {
		return nil
	}
	fields := make([]string, len(m.Axes))
	for i, axis := range m.Axes {
		fields[i] = axis.Name
	}
	return fields
}

func (m *Matrix) Compile(manifest Manifest) (*Table, error) {
	raw, err := json.Marshal(m)
	var spec Matrix
	if m == nil || err != nil || len(raw) > 32<<10 || !manifest.ValidSize() || checksum(raw) != manifest.Matrix || json.Unmarshal(raw, &spec) != nil || spec.ObjectInput != manifest.ObjectInput || spec.Engine != manifest.Engine || spec.JobSeconds != manifest.JobSeconds || spec.Retries != manifest.Retries {
		return nil, errors.New("invalid or unbound decision matrix, time limit or declared case count")
	}
	axes := spec.Axes
	if len(axes) < 1 || len(axes) > 8 || len(spec.Allow) != len(axes) || len(spec.Deny) != len(axes) || len(spec.AnyOf) == 0 || len(spec.AnyOf) > 16 {
		return nil, errors.New("supply 1 to 8 axes, one positive and one negative example and 1 to 16 rules")
	}
	if err := (&project.FunctionChecks{ObjectFields: spec.objectFields()}).CheckObjectFields(); err != nil {
		return nil, err
	}
	indices := map[string]int{}
	size := 1
	for i, a := range axes {
		_, duplicate := indices[a.Name]
		if duplicate || !a.valid() {
			return nil, fmt.Errorf("axis %d requires a unique name and one bounded range or distinct values of one type", i+1)
		}
		if size > manifest.Cases/a.size() || !a.contains(spec.Allow[i]) || !a.contains(spec.Deny[i]) {
			return nil, errors.New("matrix dimensions or example inputs are outside the declared domain")
		}
		indices[a.Name] = i
		size *= a.size()
	}
	if size != manifest.Cases {
		return nil, errors.New("declared cases must equal the product of all dimensions")
	}
	t := &Table{spec: spec, manifest: manifest}
	used := make([]bool, len(axes))
	for _, group := range spec.AnyOf {
		if len(group) < 1 || len(group) > 16 {
			return nil, errors.New("use 1 to 16 comparisons in each rule")
		}
		var rule []predicate
		for _, c := range group {
			i, ok := indices[c.Left]
			if !ok || (c.Right == "") != (c.Value != nil) {
				return nil, errors.New("a comparison needs a named left axis and either a right axis or a constant")
			}
			test := predicate{i, -1, c.Op, project.Scalar{}}
			used[i] = true
			if c.Value != nil {
				test.value = *c.Value
			} else {
				k, ok := indices[c.Right]
				if !ok || k == i {
					return nil, errors.New("name a different axis on the right")
				}
				test.right, test.value = k, axes[k].at(0)
				used[k] = true
			}
			kind := scalarKind(axes[i].at(0))
			if scalarKind(test.value) != kind {
				return nil, errors.New("comparison operands must have the same type")
			}
			switch c.Op {
			case "eq", "ne":
			case "lt", "le", "gt", "ge":
				if kind != 'i' {
					return nil, errors.New("only integers support ordering")
				}
			default:
				return nil, errors.New("choose eq, ne, lt, le, gt or ge")
			}
			rule = append(rule, test)
		}
		t.rules = append(t.rules, rule)
	}
	for _, ok := range used {
		if !ok {
			return nil, errors.New("every input axis must take part in an expected result rule")
		}
	}
	if !t.answer(spec.Allow) || t.answer(spec.Deny) {
		return nil, errors.New("the expected rules disagree with the positive or negative example")
	}
	return t, nil
}

// PageBoundary checks a provisional count mathematically without expanding
// any cases. The last page is the grade and can never be reported early.
func (e Entry) PageBoundary(completed int) bool {
	if completed < 1 || completed >= e.Count || e.Count > MaxMatrixBatch || strconv.IntSize != 64 {
		return false
	}
	pages := (e.Count + 95) / 96
	next := (completed*pages + e.Count - 1) / e.Count
	return next*e.Count/pages == completed
}

// Both execution engines use the same validated, balanced page boundaries.
// Avoid a one-case tail and keep the provisional counter deterministic.
func (t *Table) walkPages(entry Entry, visit func(first, end int) error) error {
	s, ok := t.manifest.Shard(entry.Number)
	if !ok || s.Entry() != entry {
		return errors.New("matrix assignment does not match the approved shard")
	}
	pages := (s.Count + 95) / 96
	for page := 0; page < pages; page++ {
		first := s.First + page*s.Count/pages
		end := s.First + (page+1)*s.Count/pages
		if err := visit(first, end); err != nil {
			return err
		}
	}
	return nil
}

func (t *Table) combination(index int, args []project.Scalar) bool {
	for k, a := range t.spec.Axes {
		args[k] = a.at(index % a.size())
		index /= a.size()
	}
	return t.answer(args)
}

// Walk materializes at most 96 cases per protected invocation. The WASI
// boundary needs an independent copy of the arguments for every test.
func (t *Table) Walk(entry Entry, visit func(*project.FunctionChecks) error) error {
	m := t.manifest
	return t.walkPages(entry, func(first, end int) error {
		c := &project.FunctionChecks{ObjectFields: t.spec.objectFields(), Path: m.Path, Function: m.Function, Cases: make([]project.FunctionCase, 0, end-first)}
		for index := first; index < end; index++ {
			args := make([]project.Scalar, len(t.spec.Axes))
			expected := t.combination(index, args)
			c.Cases = append(c.Cases, project.FunctionCase{Args: args, Expect: project.Scalar{Value: expected}})
		}
		return visit(c)
	})
}

// PolicyPage expands one tuple at a time for the in-process CEL evaluator.
// Only the current call to the visitor owns the cursor. A call to Next
// replaces the previous tuple. No guest receives a reference to it.
type PolicyPage struct {
	table    *Table
	args     []project.Scalar
	pos, end int
	first    int
	digit    [8]int
	row      [8]project.Scalar
}

func (p *PolicyPage) Remaining() int { return p.end - p.pos }
func (p *PolicyPage) Next() (args []project.Scalar, expected bool, ok bool) {
	if p.pos >= p.end {
		return nil, false, false
	}
	// Decode the first index of each page, then increment only the
	// changing inputs. The first declared axis varies fastest. Rebuilding
	// each page independently also works for shards starting mid-product.
	axes := p.table.spec.Axes
	if p.pos == p.first {
		index := p.pos
		for k, axis := range axes {
			p.digit[k] = index % axis.size()
			index /= axis.size()
			p.row[k] = axis.at(p.digit[k])
		}
	} else {
		for k, axis := range axes {
			p.digit[k]++
			if p.digit[k] < axis.size() {
				p.row[k] = axis.at(p.digit[k])
				break
			}
			p.digit[k] = 0
			p.row[k] = axis.at(0)
		}
	}
	// A caller can edit its argument buffer. Do not retain those edits.
	copy(p.args, p.row[:len(axes)])
	p.pos++
	return p.args, p.table.answer(p.args), true
}

// WalkPolicy keeps one argument buffer per job even for thousands of
// simultaneous invocations. An unfinished page is never counted.
func (t *Table) WalkPolicy(entry Entry, visit func(*PolicyPage) error) error {
	if t.manifest.Engine != PolicyEngine {
		return errors.New("a policy cursor requires a policy matrix")
	}
	p := &PolicyPage{table: t, args: make([]project.Scalar, len(t.spec.Axes))}
	return t.walkPages(entry, func(first, end int) error {
		p.first, p.pos, p.end = first, first, end
		if err := visit(p); err != nil {
			return err
		}
		if p.pos != end {
			return errors.New("policy page ended before its last combination")
		}
		return nil
	})
}

func prepareMatrix(d Definition) (*Prepared, error) {
	if d.Matrix == nil {
		return nil, errors.New("missing matrix")
	}
	data, err := json.Marshal(d.Matrix)
	if err != nil {
		return nil, err
	}
	p := &Prepared{source: d.Snapshot, matrix: data, manifest: Manifest{ObjectInput: d.Matrix.ObjectInput, Engine: d.Matrix.Engine, Matrix: checksum(data), JobSeconds: d.Matrix.JobSeconds, Retries: d.Matrix.Retries, Program: d.Hash(), Path: d.Path, Function: d.Function, Provenance: d.Provenance, Jobs: d.Jobs, Cases: d.Cases}}
	table, err := d.Matrix.Compile(p.manifest)
	if err != nil {
		return nil, err
	}
	witness := project.FunctionChecks{ObjectFields: d.Matrix.objectFields(), Path: d.Path, Function: d.Function, Cases: []project.FunctionCase{
		{Args: d.Matrix.Allow, Expect: project.Scalar{Value: true}}, {Args: d.Matrix.Deny, Expect: project.Scalar{Value: false}},
	}}
	if p.manifest.Engine == PolicyEngine {
		if _, err := table.CompilePolicy(d.Snapshot); err != nil {
			return nil, err
		}
	} else if _, err := witness.Inspect(d.Snapshot); err != nil {
		return nil, err
	}
	h := sha256.New()
	enc := json.NewEncoder(h)
	// This v1 digest tag is part of the archived evidence format.
	if err := enc.Encode([]any{"isa.decision-matrix.v1", d}); err != nil {
		return nil, err
	}
	for n := 1; n <= d.Jobs; n++ {
		s, ok := p.manifest.Shard(n)
		if !ok {
			return nil, errors.New("invalid matrix partition")
		}
		e := s.Entry()
		if err := enc.Encode(e); err != nil {
			return nil, err
		}
		raw, _ := json.Marshal(s)
		p.packs = append(p.packs, pack{e, raw})
	}
	p.manifest.Digest = hex.EncodeToString(h.Sum(nil))
	return p, nil
}
func (p *Prepared) Matrix() *Matrix {
	if len(p.matrix) == 0 {
		return nil
	}
	var m Matrix
	if json.Unmarshal(p.matrix, &m) != nil {
		return nil
	}
	return &m
}

// Clone keeps per-attempt inputs independent even in an admission batch.
func (m *Matrix) Clone() *Matrix {
	if m == nil {
		return nil
	}
	b, err := json.Marshal(m)
	var v Matrix
	if err != nil || json.Unmarshal(b, &v) != nil {
		return nil
	}
	return &v
}
