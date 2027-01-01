package core

import (
	"slices"
	"strings"
	"time"
)

// Bound the number of indexed starts as well as the public-event history
// fetched for each. Refuse to compute any ratios on an incomplete cohort.
const WorkspaceOutcomeLimit = 500

type WorkspaceChangeTotals struct {
	Route                      string         `json:"route"`
	Started                    int            `json:"started"`
	Initial                    int            `json:"initial"`
	Reentered                  int            `json:"reentered"`
	WithoutFollowUp            int            `json:"withoutFollowUp"`
	Active                     int            `json:"active"`
	Waiting                    int            `json:"waiting"`
	Closed                     int            `json:"closed"`
	Withheld                   int            `json:"withheld"`
	Spent                      int64          `json:"spent"`
	Held                       int64          `json:"held"`
	PerDelivery                *int64         `json:"perDelivery,omitempty"`
	PerDeliveryWithoutFollowUp *int64         `json:"perDeliveryWithoutFollowUp,omitempty"`
	MedianDeliveryMS           *int64         `json:"medianDeliveryMs,omitempty"`
	Activity                   ChangeActivity `json:"activity"`
}

type WorkspaceChangeReport struct {
	AsOf     time.Time               `json:"asOf"`
	From     time.Time               `json:"from"`
	Until    time.Time               `json:"until"`
	Window   string                  `json:"window"`
	Limit    int                     `json:"limit"`
	Complete bool                    `json:"complete"`
	Scanned  int                     `json:"scanned"`
	Excluded int                     `json:"excluded"`
	Groups   []WorkspaceChangeTotals `json:"groups"`
}

// Only the opening time, delivery time, counters and route facts leave
// PostgreSQL. Recheck the indexed owner on each dependency. A mismatch
// yields a missing fact and fails closed rather than shrinking the sample.
const workspaceChanges = `
 WITH recent AS MATERIALIZED (
    SELECT mission, opened_at, owner_id FROM ensemble.owner_attention
    WHERE tenant=$1 AND space=$2 AND opened_at>=$3 AND opened_at<$4
    ORDER BY opened_at DESC,mission DESC LIMIT $6
 )
 SELECT jsonb_build_object(
   'opened',opened_at,'activity',activity,'delivered',delivered,` + changeFacts + `)
 FROM recent
 LEFT JOIN LATERAL (
    SELECT data FROM ensemble.missions
    WHERE tenant=$1 AND space=$2 AND id=recent.mission AND data->>'owner'=recent.owner_id OFFSET 0
 ) m ON true` + changeTimeline

// The interval selects which missions started together, not which
// expenses occurred in the interval. Always use their entire current cost.
func (t *Tx) WorkspaceOutcomes(window, until string) (WorkspaceChangeReport, error) {
	var out WorkspaceChangeReport
	if !t.Actor.Admin() {
		return out, ErrDenied
	}
	if window == "" {
		window = "7d"
	}
	durations := map[string]time.Duration{"5m": 5 * time.Minute, "1h": time.Hour, "24h": 24 * time.Hour, "7d": 7 * 24 * time.Hour, "30d": 30 * 24 * time.Hour}
	size, ok := durations[window]
	if !ok {
		return out, ErrInvalid
	}
	end := t.Now.UTC().Truncate(time.Microsecond)
	if until != "" {
		stamp, err := time.Parse(time.RFC3339Nano, until)
		if err != nil || stamp.Year() < 2000 || stamp.After(end) || len(until) > 27 || !strings.HasSuffix(until, "Z") || len(until) > 20 && until[19] != '.' {
			return out, ErrInvalid
		}
		end = stamp
	}
	start := end.Add(-size)
	defer t.preferRange()()
	rows := list[changeRecord](t, workspaceChanges, t.Tenant, t.Space, start, end, DeviceModel, WorkspaceOutcomeLimit+1)
	if t.failure != nil {
		return out, t.failure
	}
	out = WorkspaceChangeReport{AsOf: t.Now.UTC(), From: start, Until: end, Window: window, Limit: WorkspaceOutcomeLimit, Scanned: len(rows), Complete: len(rows) <= WorkspaceOutcomeLimit, Groups: []WorkspaceChangeTotals{}}
	if !out.Complete {
		return out, nil
	}
	groups := map[string]*ChangeGroup{}
	order := []string{}
	for _, r := range rows {
		if r.State == "" || r.Opened.Before(start) || !r.Opened.Before(end) {
			return WorkspaceChangeReport{}, ErrConflict
		}
		if r.Route == "" {
			out.Excluded++
			continue
		}
		g := groups[r.Route]
		if g == nil {
			g = &ChangeGroup{Route: r.Route}
			groups[r.Route] = g
			order = append(order, r.Route)
		}
		if err := g.add(r); err != nil {
			return WorkspaceChangeReport{}, err
		}
	}
	for _, route := range order {
		out.Groups = append(out.Groups, workspaceTotals(groups[route]))
	}
	return out, nil
}

func workspaceTotals(g *ChangeGroup) WorkspaceChangeTotals {
	g.rates()
	totals := WorkspaceChangeTotals{
		Route: g.Route, Started: len(g.Items), Initial: g.Initial, Reentered: g.Reentered,
		WithoutFollowUp: g.WithoutFollowUp, Active: g.Active, Waiting: g.Waiting,
		Closed: g.Closed, Withheld: g.Withheld, Spent: g.Spent, Held: g.Held,
		PerDelivery: g.PerDelivery, PerDeliveryWithoutFollowUp: g.PerDeliveryWithoutFollowUp,
		Activity: g.Activity,
	}
	var elapsed []int64
	for _, item := range g.Items {
		if item.Delivered != nil {
			elapsed = append(elapsed, item.Delivered.Sub(item.Opened).Milliseconds())
		}
	}
	if n := len(elapsed); n != 0 {
		slices.Sort(elapsed)
		ms := (elapsed[(n-1)/2] + elapsed[n/2]) / 2
		totals.MedianDeliveryMS = &ms
	}
	return totals
}
