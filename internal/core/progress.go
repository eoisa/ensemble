package core

import (
	"fmt"
	"time"
)

// MatrixProgress is the latest reported count among unfinished jobs.
// Exclude the entire record from grading, capacity and spend accounting.
// Progress can decrease on settlement, cancellation or lease loss.
type MatrixProgress struct {
	Jobs     int       `json:"jobs"`
	Cases    int       `json:"cases"`
	At       time.Time `json:"at"`
	Notified time.Time `json:"notified"`
}

// Only the authenticated executor of a current lease can advance the
// sample. The immutable input, renewal deadline and plan do not change.
func (t *Tx) sampleProgress(m *Mission, tasks []Task, jobs []Job) error {
	changed := false
	for i, j := range jobs {
		n := j.PageCases
		if n == 0 {
			continue
		}
		x := &tasks[i]
		if m.Mode != Evaluation || m.Corpus == nil || m.Corpus.Matrix == "" || x.Pack == nil || x.Provider != m.CheckProvider() ||
			!m.Corpus.Accepts(*x.Pack) || !x.Pack.PageBoundary(n) || n < x.Partial {
			return ErrInvalid
		}
		if n == x.Partial {
			continue
		}
		if m.Partial == nil {
			m.Partial = &MatrixProgress{}
		}
		p := m.Partial
		if x.Partial == 0 {
			p.Jobs++
		}
		p.Cases += n - x.Partial
		x.Partial = n
		p.At = t.Now
		changed = true
	}
	if !changed {
		return nil
	}
	p := m.Partial
	gradedJobs, gradedCases := 0, 0
	if m.Tally != nil {
		gradedJobs, gradedCases = m.Tally.Jobs, m.Tally.Cases
	}
	if p.Jobs+gradedJobs > m.Corpus.Jobs || p.Cases+gradedCases >= m.Corpus.Cases {
		return ErrInvalid
	}
	if t.Now.Sub(p.Notified) >= Lease/3 {
		p.Notified = t.Now
		t.Event(m.ID, "evaluation.progress", fmt.Sprintf("%d cases reported across %d unfinished jobs. Outcomes pending.", p.Cases, p.Jobs))
	}
	// Preserve the scheduler's last state-transition time. A long-running
	// mission should not change queue position at every heartbeat.
	t.save("missions", m.ID, m)
	return t.failure
}

// Roll a job out of the provisional total before accepting any grade or
// releasing its attempt. The caller stores both changes in one transaction.
func (t *Tx) clearProgress(m *Mission, x *Task) {
	if x.Partial == 0 {
		return
	}
	p := m.Partial
	if p == nil || p.Jobs < 1 || p.Cases < x.Partial || (p.Cases == x.Partial) != (p.Jobs == 1) {
		t.fail(ErrConflict)
		return
	}
	p.Jobs--
	p.Cases -= x.Partial
	x.Partial = 0
	if p.Jobs == 0 {
		m.Partial = nil
	}
}
