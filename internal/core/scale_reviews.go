package core

import (
	"fmt"
	"time"
)

// A review request permits the service to ask a question. It grants no
// extra slots, spending authority, publication or retry allowance.
type ScaleReview struct {
	Through    int       `json:"through"`
	Pending    string    `json:"pending,omitempty"`
	CheckAfter time.Time `json:"checkAfter,omitzero"`
}

func (t *Tx) requestScaleReviews(m *Mission, in NewMission) error {
	if in.ReviewSlots == 0 && !in.ReviewLarge {
		return nil
	}
	if !t.Actor.Admin() || m.LocalModel != "" {
		return ErrDenied
	}
	if in.ReviewSlots <= m.Slots || in.ReviewSlots > min(t.Workspace.MaxWorkers, 35000) ||
		m.Corpus != nil && in.ReviewSlots > m.Corpus.Jobs {
		return ErrLimit
	}
	if in.ReviewLarge != (in.ReviewSlots > 1000) || in.ReviewLarge && !t.Workspace.AllowLarge {
		return ErrDenied
	}
	m.ScaleReview = &ScaleReview{Through: in.ReviewSlots}
	return nil
}

func (t *Tx) endScaleReviews(m *Mission) {
	review := m.ScaleReview
	m.ScaleReview = nil
	if review != nil && review.Pending != "" {
		t.exec(`UPDATE ensemble.decisions SET data=data||'{"state":"superseded"}'::jsonb
    WHERE tenant=$1 AND space=$2 AND mission=$3 AND id=$4 AND data->>'state'='pending'`, t.Tenant, t.Space, m.ID, review.Pending)
	}
}

func (t *Tx) reviewMatches(m Mission, d Decision) bool {
	r := m.ScaleReview
	return r != nil && m.State == "running" && d.Kind == "scale" && d.Requester == "ensemble-system" &&
		r.Pending == d.ID && r.Through == d.ReviewThrough && r.Through <= min(t.Workspace.MaxWorkers, 35000) &&
		d.Proposed == int64(min(NextWorkerLimit(m.Slots), r.Through)) && d.Proposed > int64(m.Slots) &&
		(d.Proposed <= 1000 || t.Workspace.AllowLarge)
}

// Run only in admission, under the workspace lock, when a worker has room
// and this mission has none. Keep going at the existing limit while the
// owner decides. A rejected or expired proposal never starts a fresh loop.
func (t *Tx) considerScale(m Mission) {
	r := m.ScaleReview
	if r == nil || r.Pending != "" || r.Through <= m.Slots || m.State != "running" || m.LocalModel != "" ||
		t.Actor.Role != "system" || t.Workspace.Frozen || t.Now.Before(r.CheckAfter) {
		return
	}
	proposed := min(NextWorkerLimit(m.Slots), r.Through)
	extra := proposed - m.Slots
	counts := t.counts(m)
	if extra <= 0 || counts.Leased != m.Slots || counts.Ready < extra {
		return
	}
	// Process telemetry can suppress a useless request. It can never make
	// a worker eligible. Don't reprice a large queue on every idle poll.
	r.CheckAfter = t.Now.Add(10 * time.Second)
	defer func() { t.save("missions", m.ID, m) }()
	var pending bool
	t.read(`SELECT EXISTS(SELECT 1 FROM ensemble.decisions WHERE mission=$1
  AND data->>'state'='pending' AND (data->>'expires')::timestamptz>$2)`, &pending, m.ID, t.Now)
	if pending || t.unsettled(m.ID) || t.openIncident(m.ID) {
		return
	}
	var reported int
	t.read(`SELECT coalesce(sum(c.slots),0) FROM ensemble.worker_checkins c JOIN ensemble.workspaces w
   USING(tenant,space,config_version,incarnation)
   WHERE c.tenant=$1 AND c.space=$2 AND c.seen_at>$3::timestamptz-interval '30 seconds' AND c.seen_at <= $3`,
		&reported, t.Tenant, t.Space, t.Now)
	if reported < proposed {
		return
	}
	reason := fmt.Sprintf("All %d slots are leased. The forecast fits %d additional assignments under current limits. Processes reported %d slots in the last 30 seconds. Some may be shared or no longer available.", m.Slots, extra, reported)
	d, candidate, err := t.increaseTerms(m, Control{Action: "scale", Proposed: int64(proposed), OptIn: r.Through > 1000, Text: reason})
	if err != nil {
		return
	}
	estimate, err := t.preview(candidate)
	if err != nil || estimate.State != "running" || estimate.Fits != extra || estimate.Free != extra {
		return
	}
	d.ReviewThrough = r.Through
	r.Pending = t.saveProposal(m, d, estimate).ID
}
