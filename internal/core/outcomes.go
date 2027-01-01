package core

import "time"

const OutcomeWindow = 100

// Count public service events, never message excerpts or actor names.
// These fields describe separate actions, not inferred motives or minutes.
type ChangeActivity struct {
	Approved int  `json:"approved"`
	Rejected int  `json:"rejected"`
	Steered  int  `json:"steered"`
	Answered int  `json:"answered"`
	Resumed  int  `json:"resumed"`
	Blocked  int  `json:"blocked"`
	Limited  bool `json:"limited"`
}

func (h *ChangeActivity) sum(v ChangeActivity) {
	h.Approved += v.Approved
	h.Rejected += v.Rejected
	h.Steered += v.Steered
	h.Answered += v.Answered
	h.Resumed += v.Resumed
	h.Blocked += v.Blocked
	h.Limited = h.Limited || v.Limited
}

// ChangeOutcome is a projection of the current service record. It contains
// neither the proposed edit nor a capability to export or publish one.
type ChangeOutcome struct {
	Mission         string         `json:"mission"`
	Goal            string         `json:"goal"`
	Revision        int            `json:"revision"`
	Generation      int            `json:"generation"`
	State           string         `json:"state"`
	Opened          time.Time      `json:"opened"`
	Forum           bool           `json:"forum"`
	Spent           int64          `json:"spent"`
	Held            int64          `json:"held"`
	Activity        ChangeActivity `json:"activity"`
	Delivered       *time.Time     `json:"delivered,omitempty"`
	Result          string         `json:"result"`
	WithoutFollowUp bool           `json:"withoutFollowUp"`
}

type ChangeGroup struct {
	Route                      string          `json:"route"`
	Initial                    int             `json:"initial"`
	WithoutFollowUp            int             `json:"withoutFollowUp"`
	PerDeliveryWithoutFollowUp *int64          `json:"perDeliveryWithoutFollowUp,omitempty"`
	Reentered                  int             `json:"reentered"`
	Active                     int             `json:"active"`
	Waiting                    int             `json:"waiting"`
	Closed                     int             `json:"closed"`
	Withheld                   int             `json:"withheld"`
	Spent                      int64           `json:"spent"`
	Held                       int64           `json:"held"`
	PerDelivery                *int64          `json:"perDelivery,omitempty"`
	Activity                   ChangeActivity  `json:"activity"`
	Items                      []ChangeOutcome `json:"items"`
}

type ChangeSummary struct {
	Now      time.Time     `json:"now"`
	Scanned  int           `json:"scanned"`
	More     bool          `json:"more"`
	Excluded int           `json:"excluded"`
	Groups   []ChangeGroup `json:"groups"`
}

type changeRecord struct {
	ChangeOutcome
	Route    string `json:"route"`
	Withheld bool   `json:"withheld"`
	Selected bool   `json:"selected"`
}

// Limit the owner index first. A partial index finds at most 64 public
// actions per request. Avoid a walk over all events, tasks, posts
// or financial ledger of a potentially very large mission. An incomplete
// publication is still a change request, including in readback-only mode.
// Use the same withdrawn-title rule as the workspace mission index.
const recentOutcomes = `
 WITH recent AS MATERIALIZED (
    SELECT mission, opened_at ` + ownAttention + `
    ORDER BY opened_at DESC,mission DESC LIMIT $4
 )
 SELECT jsonb_build_object(
   'mission',mission,'opened',opened_at,'activity',activity,'delivered',delivered,'goal',left(` + displayGoal + `,240),` + changeFacts + `)
 FROM recent
 CROSS JOIN LATERAL (
    SELECT data FROM ensemble.missions
    WHERE tenant=$1 AND space=$2 AND id=recent.mission AND data->>'owner'=$3 OFFSET 0
 ) m` + changeTimeline

const changeFacts = `
   'withheld',` + titleHeld + `,'state',data->'state','forum',data->'forum',
   'revision',data->'revision','generation',data->'generation',
   'spent',data->'spent','held',data->'held',
   'selected',coalesce(data->>'candidate','')<>'',
   'route',CASE
     WHEN data ? 'corpus' OR data ? 'repeatPost' OR data ? 'investigationOf'
          OR data->>'deliverable'='report' THEN ''
     WHEN data->>'mode'='local' AND coalesce(data->>'localModel','')='' THEN 'practice'
     WHEN data->>'deliverable' IS DISTINCT FROM 'change' THEN ''
     WHEN data->>'mode'='local' AND data->>'localModel'=$5 THEN 'device'
     WHEN data->>'mode'='connected' AND data->>'publish'='true' THEN 'publish'
     WHEN data->>'mode'='connected' THEN 'connected'
     ELSE '' END`

const changeTimeline = `
 CROSS JOIN LATERAL (
     SELECT max(stamp) FILTER(WHERE kind='mission.delivered') AS delivered,
         jsonb_build_object(
           'approved',count(*) FILTER(WHERE kind='decision.approved'),
           'rejected',count(*) FILTER(WHERE kind='decision.rejected'),
           'steered',count(*) FILTER(WHERE kind='conversation.steer'),
           'answered',count(*) FILTER(WHERE kind='conversation.clarification'),
           'resumed',count(*) FILTER(WHERE kind='mission.resumed'),
           'blocked',count(*) FILTER(WHERE kind='mission.blocked'),
           'limited',count(*)=64) AS activity
     FROM (
        SELECT data->>'kind' AS kind,
               CASE WHEN data->>'kind'='mission.delivered' THEN (data->>'at')::timestamptz END AS stamp
        FROM ensemble.events
        WHERE tenant=$1 AND space=$2 AND mission=recent.mission AND public_seq IS NOT NULL AND data->>'kind' IN
 ('mission.delivered','conversation.steer','conversation.clarification',
  'mission.resumed','mission.blocked','decision.approved','decision.rejected')
        ORDER BY seq DESC LIMIT 64
     ) last_events
 ) e ORDER BY opened_at DESC,mission DESC`

func (t *Tx) ChangeOutcomes() (ChangeSummary, error) {
	var out ChangeSummary
	if t.Actor.Role == "service" || t.Actor.Role == "system" {
		return out, ErrDenied
	}
	defer t.preferRange()()
	rows := list[changeRecord](t, recentOutcomes, t.Tenant, t.Space, t.Actor.ID, OutcomeWindow+1, DeviceModel)
	if t.failure != nil {
		return out, t.failure
	}
	out.Now = t.Now
	out.More = len(rows) > OutcomeWindow
	out.Scanned = min(len(rows), OutcomeWindow)
	out.Groups = []ChangeGroup{}
	groupIndex := map[string]int{}
	for _, r := range rows[:out.Scanned] {
		if r.Route == "" {
			out.Excluded++
			continue
		}
		i, ok := groupIndex[r.Route]
		if !ok {
			i = len(out.Groups)
			out.Groups = append(out.Groups, ChangeGroup{Route: r.Route})
			groupIndex[r.Route] = i
		}
		if err := out.Groups[i].add(r); err != nil {
			return ChangeSummary{}, err
		}
	}
	for i := range out.Groups {
		g := &out.Groups[i]
		g.rates()
	}
	return out, nil
}

func (g *ChangeGroup) rates() {
	// Both rates include spending on every attempt. A single
	// outstanding reservation leaves the whole group's cost pending.
	if g.Held == 0 {
		per := func(n int) *int64 {
			if n == 0 {
				return nil
			}
			v := (g.Spent + int64(n)/2) / int64(n)
			return &v
		}
		g.PerDelivery = per(g.Initial + g.Reentered)
		g.PerDeliveryWithoutFollowUp = per(g.WithoutFollowUp)
	}
}

func (g *ChangeGroup) add(r changeRecord) error {
	// All values are microdollars. Keep sums exact in JSON clients.
	const maxSafe = 1<<53 - 1
	if r.Spent < 0 || r.Held < 0 || r.Spent > maxSafe-g.Spent || r.Held > maxSafe-g.Held {
		return ErrLimit
	}
	r.WithoutFollowUp = false
	g.Activity.sum(r.Activity)
	g.Spent += r.Spent
	g.Held += r.Held
	switch {
	case r.Withheld:
		r.Goal = ""
		g.Withheld++
		r.Result = "withheld"
	case r.State == "delivered" && r.Selected && r.Generation > 0 && r.Revision > 0 && r.Delivered != nil && !r.Delivered.Before(r.Opened):
		// Both delivery paths require an accepted candidate and verdict.
		// Publication also requires the four matching receipts. This says
		// nothing about human approvals, model turns or real product lift.
		if r.Revision == 1 && r.Generation == 1 {
			g.Initial++
			r.Result = "initial"
			// This measures only the listed public controls. A restart,
			// partial event history or open hold can never qualify. Reading
			// the mission or helping through a forum is outside this count.
			if r.Held == 0 && r.Activity == (ChangeActivity{}) {
				r.WithoutFollowUp = true
				g.WithoutFollowUp++
			}
		} else {
			g.Reentered++
			r.Result = "reentered"
		}
	case r.State == "running" || r.State == "publishing":
		g.Active++
		r.Result = "active"
	case r.State == "paused" || r.State == "blocked" || r.State == "partial":
		g.Waiting++
		r.Result = "waiting"
	default:
		g.Closed++
		r.Result = "closed"
	}
	if r.Result != "initial" && r.Result != "reentered" {
		r.Delivered = nil
	}
	g.Items = append(g.Items, r.ChangeOutcome)
	return nil
}
