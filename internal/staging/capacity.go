package staging

import (
	"errors"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/workset"
)

// MatrixPlacement describes a single configured task worker role. Never
// include the API, publisher, idle replicas or queued jobs in Busy.
type MatrixPlacement struct {
	Replicas    int       `json:"workerReplicas"`
	Slots       int       `json:"slotsPerWorker"`
	Seats       int       `json:"workerSlots"`
	Busy        int       `json:"initiallyAssigned"`
	Interrupted int       `json:"atRisk"`
	Remaining   int       `json:"uninterrupted"`
	Total       Footprint `json:"allRoles"`
}

type CapacityCheck struct {
	Nodes         *WorkerNodes     `json:"nodes,omitempty"`
	Scenario      string           `json:"scenario"`
	Source        string           `json:"sourceDigest"`
	Target        int              `json:"target"`
	Loss          int              `json:"lostWorkerReplicas"`
	Jobs          int              `json:"jobs"`
	Retries       int              `json:"retryAllowance"`
	WorkerSeconds int              `json:"workerSeconds"`
	Limit         int              `json:"missionSlotCeiling"`
	DatabaseLimit int              `json:"connectionBudget"`
	Current       MatrixPlacement  `json:"current"`
	Alternative   *MatrixPlacement `json:"alternative,omitempty"`
	Findings      []string         `json:"findings"`
}

func (r CapacityCheck) place(p Plan) MatrixPlacement {
	tasks := p.Workers
	var total Footprint
	total.add(tasks)
	total.add(p.API)
	if p.Publisher != nil {
		total.add(*p.Publisher)
	}
	seats := tasks.Replicas * tasks.Slots
	initial := min(r.Jobs, r.Limit, seats)
	atRisk := min(initial, r.Loss*tasks.Slots)
	return MatrixPlacement{Replicas: tasks.Replicas, Slots: tasks.Slots, Seats: seats, Busy: initial, Interrupted: atRisk, Remaining: initial - atRisk, Total: total}
}

func (r CapacityCheck) fits(m MatrixPlacement) bool {
	return m.Remaining >= r.Target && m.Interrupted <= r.Retries
}

// CheckCapacity asks about one moment, after simultaneous loss and before
// any replacement or new assignment. The initial team uses all eligible slots
// and lost replicas are as busy as possible. There are no earlier retries.
func CheckCapacity(c *config.Config, p Plan, source *workset.Prepared, target, lost int) (CapacityCheck, error) {
	var r CapacityCheck
	if err := p.validate(c); err != nil {
		return r, err
	}
	if source == nil || target < 1 || target > workset.MaxJobs || lost < 0 || lost > p.Workers.Replicas {
		return r, errors.New("choose a positive target up to 35000 and a loss within the configured worker replica count")
	}
	w := c.Workspaces[0]
	m := source.Manifest()
	if w.Evaluator == nil || m.Matrix == "" || w.EvaluationEngine() != m.Engine || !c.MatrixLimits(w.Scope).Permits(m) {
		return r, errors.New("the matrix must match the configured evaluator and workload limits")
	}
	limit := w.Policy.MaxWorkers
	if p.Publisher != nil {
		limit -= p.Publisher.Replicas * p.Publisher.Slots
	}
	if !w.Policy.AllowLarge {
		limit = min(limit, 1000)
	}
	r = CapacityCheck{Scenario: "before_reassignment", Source: m.Digest, Target: target, Loss: lost, Jobs: m.Jobs, Retries: m.Retries,
		WorkerSeconds: (m.Jobs + m.Retries) * m.JobSeconds, Limit: limit, DatabaseLimit: p.Database.Connections, Findings: []string{}}
	r.Current = r.place(p)
	if r.Jobs < target {
		r.Findings = append(r.Findings, "too_few_jobs")
	}
	if r.Limit < target {
		r.Findings = append(r.Findings, "mission_limit")
	}
	if r.Current.Seats < target {
		r.Findings = append(r.Findings, "worker_slots")
	}
	if r.Current.Busy >= target && r.Current.Remaining < target {
		r.Findings = append(r.Findings, "worker_loss")
	}
	if r.Current.Interrupted > r.Retries {
		r.Findings = append(r.Findings, "retry_allowance")
	}
	if r.fits(r.Current) || min(r.Jobs, r.Limit) < target {
		return r, nil
	}

	if alternative, ok := r.alternative(p); ok {
		if err := alternative.validate(c); err != nil {
			return CapacityCheck{}, errors.New("alternative worker plan failed validation")
		}
		shape := r.place(alternative)
		r.Alternative = &shape
	}
	return r, nil
}

func (r CapacityCheck) alternative(p Plan) (Plan, bool) {
	target, lost := r.Target, r.Loss
	// Consider only equal or smaller replicas. For a fixed slot count
	// additional replicas cannot help if the minimum count violates the
	// workload, worker, retry or database bounds. Break ties in favor of
	// fewer slots so less work depends on a single replica.
	var best Plan
	for slots := min(p.Workers.Slots, core.MaxPolicySlots); slots >= 1; slots-- {
		replicas := max(p.WorkerMinDomains, (target+slots-1)/slots+lost)
		if replicas*slots > r.Limit || target+lost*slots > r.Jobs || lost*slots > r.Retries {
			continue
		}
		if best.Workers.Replicas != 0 && best.Workers.Replicas < replicas {
			break
		}
		candidate := p
		candidate.Workers.Slots, candidate.Workers.Replicas = slots, replicas
		shape := r.place(candidate)
		if shape.Total.Connections <= int64(r.DatabaseLimit) && r.fits(shape) {
			best = candidate
		}
	}
	return best, best.Workers.Replicas > 0
}
