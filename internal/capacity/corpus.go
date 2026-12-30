package capacity

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/eoisa/isa-harness/internal/workset"
)

// An assignment can be issued without finishing, or finish without
// a timing interval long enough to count. Neither implies the other.
type Evaluation struct {
	workset.Entry
	Attempt    string `json:"attempt,omitempty"`
	Generation int    `json:"generation,omitempty"`
	Passed     *int   `json:"passed,omitempty"`
}

type Coverage struct {
	Assigned int           `json:"assigned"`
	Finished workset.Tally `json:"finished"`
	Complete bool          `json:"complete"`
}

func (w Window) Commitment() string {
	if w.Corpus == (workset.Profile{}) {
		return ""
	}
	data, _ := json.Marshal([]any{"isa.capacity.work.v1", w.Corpus})
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (l *Ledger) prepare() error {
	w := l.window
	c := w.Corpus
	final := w.Final != (workset.Tally{})
	if c == (workset.Profile{}) {
		if final {
			return errors.New("missing registered corpus")
		}
		return nil
	}
	if !workset.Fingerprint(c.Digest) || !workset.Fingerprint(c.Checker) || !workset.Fingerprint(c.Program) ||
		!valid(c.Function) || c.Path == "" || c.Provenance == "" || c.Jobs < 1 || c.Jobs > workset.MaxJobs ||
		c.Cases < 2*c.Jobs || c.Cases > 96*c.Jobs || c.Cases > workset.MaxCases ||
		final && (!w.Final.Valid(workset.Range{First: 1, Last: c.Jobs}) || w.Final.Cases != c.Cases) {
		return errors.New("invalid declared jobs or final tally")
	}
	l.jobs = map[int]bool{}
	l.receipts = map[string]bool{}
	return nil
}
func (l *Ledger) compare(set *workset.Prepared, planID string) error {
	if planID != "" && l.window.Plan.ID != planID {
		return errors.New("different measurement plan")
	}
	if set != nil {
		if l.jobs == nil || set.Manifest() != l.window.Corpus.Manifest {
			return errors.New("different evaluation corpus")
		}
		l.verified = set
	}
	return nil
}
func (l *Ledger) credit(a Assignment) error {
	job := a.Job
	if l.jobs == nil {
		if job != nil {
			return errors.New("job without a corpus")
		}
		return nil
	}
	if job == nil {
		if len(a.Attempts) > 0 {
			return errors.New("timing for a coordinator or unregistered worker")
		}
		return nil
	}
	if job.Number < 1 || job.Number > l.window.Corpus.Jobs || job.Count < 2 || job.Count > 96 ||
		!workset.Fingerprint(job.Digest) || l.jobs[job.Number] || l.receipts[job.Digest] {
		return errors.New("invalid or duplicate job number or digest")
	}
	if set := l.verified; set != nil {
		if e, ok := set.Entry(job.Number); !ok || e != job.Entry {
			return errors.New("job does not match the independent corpus")
		}
	}
	if job.Passed == nil {
		if len(a.Attempts) > 0 || job.Attempt != "" || job.Generation != 0 {
			return errors.New("work without a settled grade")
		}
	} else {
		if !valid(job.Attempt) || job.Generation < 1 || l.receipts["attempt/"+job.Attempt] || *job.Passed < 0 || *job.Passed > job.Count || len(a.Attempts) > 1 {
			return errors.New("invalid or duplicate grade")
		}
		for _, attempt := range a.Attempts {
			if attempt.Role != "worker" || attempt.Worker != a.ID || attempt.Generation != job.Generation {
				return errors.New("grade and worker identity differ")
			}
			for _, span := range attempt.Spans {
				if span.Evidence != "test_progress" {
					return errors.New("unexpected evidence for a protected evaluation")
				}
			}
		}
		l.receipts["attempt/"+job.Attempt] = true
		g := workset.Grade{Entry: job.Entry, Passed: *job.Passed}
		l.coverage.Finished.Add(g.Tally())
	}
	l.jobs[job.Number] = true
	l.receipts[job.Digest] = true
	l.coverage.Assigned++
	return nil
}
func (l *Ledger) finish() (Coverage, error) {
	c, w := l.coverage, l.window
	got := c.Finished
	if got.Cases > w.Corpus.Cases || got.Jobs == w.Corpus.Jobs && got.Cases != w.Corpus.Cases {
		return Coverage{}, errors.New("protected example totals differ")
	}
	if w.Final != (workset.Tally{}) {
		if got != w.Final || got.Jobs != w.Corpus.Jobs {
			return Coverage{}, errors.New("missing or inconsistent grades for a delivered evaluation")
		}
		c.Complete = true
	}
	return c, nil
}
