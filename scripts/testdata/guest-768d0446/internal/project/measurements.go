package project

import (
	"cmp"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/bits"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Submission is the only type that can contain measurement input rows.
// Snapshots, worker jobs, verifiers and repository writes use Snapshot.
type Submission struct {
	Snapshot
	Checks       *FunctionChecks `json:"checks,omitempty"`
	Measurements []Measurement   `json:"measurements,omitempty"`
}

// Measurement describes disjoint samples in an aggregate-count CSV. It
// cannot reference a path or supply a program, URL or model instruction.
type Measurement struct {
	Name      string  `json:"name"`
	CSV       string  `json:"csv"`
	Group     string  `json:"group"`
	Successes string  `json:"successes"`
	Trials    string  `json:"trials"`
	Filter    *Filter `json:"filter,omitempty"`
}
type Filter struct {
	Column string `json:"column"`
	Equals string `json:"equals"`
}

type Rate struct {
	Group     string `json:"group"`
	Rank      int    `json:"rank"`
	Samples   int    `json:"samples"`
	Successes uint64 `json:"successes"`
	Trials    uint64 `json:"trials"`
	Percent   string `json:"percent"`
}

// Baseline contains only authorized group names, aggregate counts and
// provenance. Do not embed Measurement here even with an empty CSV field.
type Baseline struct {
	Name      string  `json:"name"`
	Group     string  `json:"group"`
	Successes string  `json:"successes"`
	Trials    string  `json:"trials"`
	Filter    *Filter `json:"filter,omitempty"`
	Digest    string  `json:"digest"`
	Selected  int     `json:"selected"`
	Rows      int     `json:"rows"`
	Rates     []Rate  `json:"rates"`
}

var label = regexp.MustCompile(`^[\p{L}\p{N}_][\p{L}\p{N}_. /-]*$`)

func validLabel(s string) bool {
	return len(s) <= 48 && strings.TrimSpace(s) == s && SafeText(s, 48) && label.MatchString(s)
}

func (s Submission) Prepare() ([]Baseline, error) {
	if err := s.Snapshot.Validate(); err != nil {
		return nil, err
	}
	if s.Checks != nil {
		if _, err := s.Checks.Inspect(s.Snapshot); err != nil {
			return nil, err
		}
	}
	if len(s.Measurements) > 4 {
		return nil, errors.New("at most four measurements per source")
	}
	seen := map[string]bool{}
	var out []Baseline
	for i, m := range s.Measurements {
		k := strings.ToLower(m.Name)
		if !validLabel(m.Name) || seen[k] {
			return nil, fmt.Errorf("measurement %d needs a unique short name", i+1)
		}
		seen[k] = true
		b, err := m.calculate()
		if err != nil {
			return nil, fmt.Errorf("measurement %d: %w", i+1, err)
		}
		out = append(out, b)
	}
	return out, nil
}

// Preserve exact order even if both displayed percentages round to the same
// number. Sum limits are below JavaScript's exact integer ceiling. Products
// are compared as unsigned 128-bit pairs without conversion to floating point.
const maxCount = uint64(9_000_000_000_000_000)

func rateOrder(a, b Rate) int {
	h1, l1 := bits.Mul64(a.Successes, b.Trials)
	h2, l2 := bits.Mul64(b.Successes, a.Trials)
	return cmp.Or(cmp.Compare(h2, h1), cmp.Compare(l2, l1))
}
func percentage(successes, trials uint64) string {
	high, low := bits.Mul64(successes, 10000)
	scaled, rem := bits.Div64(high, low, trials)
	if rem*2 >= trials {
		scaled++
	}
	return fmt.Sprintf("%d.%02d%%", scaled/100, scaled%100)
}
func countField(s string) (uint64, bool) {
	if len(s) == 0 || len(s) > 16 || s[0] < '0' || s[0] > '9' {
		return 0, false
	}
	n, err := strconv.ParseUint(s, 10, 64)
	return n, err == nil && n <= maxCount
}
func (m Measurement) calculate() (Baseline, error) {
	var b Baseline
	if !SafeText(m.CSV, 256<<10) {
		return b, errors.New("CSV must be safe UTF-8 up to 256 KiB")
	}
	r := csv.NewReader(strings.NewReader(m.CSV))
	r.ReuseRecord = true
	header, err := r.Read()
	if err != nil || len(header) < 3 || len(header) > 16 {
		return b, errors.New("expected a CSV header with 3 to 16 columns")
	}
	indices := map[string]int{}
	for i, key := range header {
		if !validLabel(key) {
			return b, errors.New("invalid column label")
		}
		for k := range indices {
			if strings.EqualFold(key, k) {
				return b, errors.New("duplicate column")
			}
		}
		indices[key] = i
	}
	fields := []string{m.Group, m.Successes, m.Trials}
	if m.Filter != nil {
		if !validLabel(m.Filter.Equals) {
			return b, errors.New("invalid filter value")
		}
		fields = append(fields, m.Filter.Column)
	}
	for i, k := range fields {
		if _, ok := indices[k]; !ok || slices.Contains(fields[:i], k) {
			return b, errors.New("select distinct, exact column names from the CSV header")
		}
	}
	h := sha256.Sum256([]byte(m.CSV))
	b = Baseline{Name: m.Name, Group: m.Group, Successes: m.Successes, Trials: m.Trials, Filter: m.Filter, Digest: hex.EncodeToString(h[:])}
	groups := map[string]Rate{}
	for {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return b, errors.New("expected a rectangular CSV with valid quoting")
		}
		b.Rows++
		name := row[indices[m.Group]]
		successes, ok1 := countField(row[indices[m.Successes]])
		trials, ok2 := countField(row[indices[m.Trials]])
		if !validLabel(name) || !ok1 || !ok2 || trials == 0 || successes > trials {
			return b, fmt.Errorf("record %d needs a group and unsigned counts with successes <= positive trials", b.Rows)
		}
		if f := m.Filter; f != nil {
			value := row[indices[f.Column]]
			if !validLabel(value) {
				return b, fmt.Errorf("record %d has an invalid filter column value", b.Rows)
			}
			if value != f.Equals {
				continue
			}
		}
		b.Selected++
		a := groups[name]
		if maxCount-a.Trials < trials {
			return b, errors.New("group total exceeds the count limit")
		}
		a.Group = name
		a.Samples++
		a.Successes += successes
		a.Trials += trials
		groups[name] = a
		if len(groups) > 12 {
			return b, errors.New("at most 12 selected groups per measurement")
		}
	}
	if b.Selected == 0 {
		return b, errors.New("no measurements selected")
	}
	for _, v := range groups {
		b.Rates = append(b.Rates, v)
	}
	slices.SortFunc(b.Rates, func(a, b Rate) int { return cmp.Or(rateOrder(a, b), cmp.Compare(a.Group, b.Group)) })
	for i := range b.Rates {
		a := &b.Rates[i]
		a.Rank = i + 1
		if i > 0 && rateOrder(*a, b.Rates[i-1]) == 0 {
			a.Rank = b.Rates[i-1].Rank
		}
		a.Percent = percentage(a.Successes, a.Trials)
	}
	return b, nil
}

func (b Baseline) Summary() string {
	var text strings.Builder
	fmt.Fprintf(&text, "%s / %s by %s", b.Successes, b.Trials, b.Group)
	if b.Filter != nil {
		fmt.Fprintf(&text, " where %s = %s", b.Filter.Column, b.Filter.Equals)
	}
	fmt.Fprintf(&text, " · %d/%d records · pooled counts, highest first", b.Selected, b.Rows)
	for _, r := range b.Rates {
		fmt.Fprintf(&text, "\n#%d %s · %d/%d = %s", r.Rank, r.Group, r.Successes, r.Trials, r.Percent)
	}
	return text.String()
}
