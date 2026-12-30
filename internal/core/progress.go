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

// Validate progress before touching any clocks. A job contributes to
// this delta only when its previous value still matches under row lock.
func (t *Tx) renewProgress(m Mission, tasks []Task, jobs []Job) error {
	var delta MatrixProgress
	var progress map[string]int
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
		if progress == nil {
			progress = make(map[string]int, len(tasks))
		}
		if x.Partial == 0 {
			delta.Jobs++
		}
		delta.Cases += n - x.Partial
		progress[x.ID] = n
	}
	if err := t.advanceLeases(tasks, progress); err != nil || len(progress) == 0 {
		return err
	}
	// The shared workspace lock excludes new claims, returns, controller
	// changes and every other writer except a matrix check-in. Lock
	// this mission only after all of the group's lease updates succeeded.
	// Use a fresh value so we add to the latest committed sibling count.
	var latest Mission
	if !t.read(lookup("missions")+" FOR UPDATE", &latest, m.ID, t.Tenant, t.Space) ||
		latest.ID != m.ID || latest.Generation != m.Generation || latest.Revision != m.Revision || latest.State != "running" {
		return ErrStale
	}
	m = latest
	if m.Partial == nil {
		m.Partial = &MatrixProgress{}
	}
	p := m.Partial
	p.Jobs += delta.Jobs
	p.Cases += delta.Cases
	if t.Now.After(p.At) {
		p.At = t.Now
	}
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
	t.save("missions", m.ID, &m)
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
