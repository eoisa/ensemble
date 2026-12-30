package workset

import (
	"encoding/hex"
	"strings"
)

// Profile fixes both work and execution environment before the lead runs.
type Profile struct {
	Manifest
	Checker string `json:"checker"`
}

func Fingerprint(s string) bool {
	if len(s) != 64 || strings.ToLower(s) != s {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

type Range struct {
	First int `json:"first"`
	Last  int `json:"last"`
}

func (r Range) Size() int { return r.Last - r.First + 1 }
func (r Range) Within(jobs int) bool {
	return r.First > 0 && r.Last >= r.First && r.Last <= jobs && jobs <= MaxJobs
}

// Children balances a range into adjacent subtrees. At most 40 siblings
// are ever made together. A range of at most 40 is divided into leaf jobs.
func (r Range) Children() []Range {
	if !r.Within(MaxJobs) {
		return nil
	}
	n := r.Size()
	width := 1
	for n > 40*width {
		width *= 40
	}
	teams := (n + width - 1) / width
	ranges := make([]Range, teams)
	for i := range ranges {
		ranges[i] = Range{r.First + i*n/teams, r.First + (i+1)*n/teams - 1}
	}
	return ranges
}

type Grade struct {
	Entry
	Checker string `json:"checker"`
	Passed  int    `json:"passed"`
}

func (g Grade) Matches(e Entry, profile string) bool {
	return g.Entry == e && g.Passed >= 0 && g.Passed <= e.Count && e.Count >= 2 && e.Count <= 96 && g.Checker == profile
}

type Tally struct {
	Jobs    int `json:"jobs"`
	Passing int `json:"passing"`
	Cases   int `json:"cases"`
	Passed  int `json:"passed"`
}

func (g Grade) Tally() Tally {
	t := Tally{Jobs: 1, Cases: g.Count, Passed: g.Passed}
	if g.Passed == g.Count {
		t.Passing = 1
	}
	return t
}
func (t *Tally) Add(s Tally) {
	t.Jobs += s.Jobs
	t.Passing += s.Passing
	t.Cases += s.Cases
	t.Passed += s.Passed
}
func (t Tally) Valid(r Range) bool {
	return t.Jobs == r.Size() && t.Passing >= 0 && t.Passing <= t.Jobs &&
		t.Cases >= t.Jobs*2 && t.Cases <= t.Jobs*96 && t.Passed >= 2*t.Passing && t.Passed <= t.Cases &&
		t.Cases-t.Passed >= t.Jobs-t.Passing && t.Cases-t.Passed <= 96*(t.Jobs-t.Passing)
}
