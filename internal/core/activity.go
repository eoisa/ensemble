package core

import (
	"strings"
	"time"

	"github.com/eoisa/isa-harness/internal/capacity"
	"github.com/eoisa/isa-harness/internal/observed"
)

// Only the trusted provider adapter can produce progress. Neither Action nor
// a chat or board payload includes a timing field. This runs after the
// application has accepted the action and before the transaction commits.
func (t *Tx) observe(m Mission, x Task, r Outcome) {
	if r.Stream.Empty() || r.Failure != "" || r.Uncertain || r.Output <= 0 || !ValidID(r.Reference) || x.Revision != m.Revision ||
		m.Withheld >= m.Revision || r.Clock.At().IsZero() || !r.Clock.At().Before(t.Now) {
		return
	}
	provider, _, _ := strings.Cut(x.Provider, "/")
	connected := m.Mode == Connected && (provider == "openai" || provider == "anthropic")
	device := m.Mode == Local && m.LocalModel == DeviceModel && x.Provider == "local/"+DeviceModel
	if !connected && !device {
		return
	}
	spans := r.Stream.Project(m.Created, r.Clock, t.clock)
	if len(spans) == 0 {
		return
	}
	role := x.Role
	switch role {
	case "analyst", "builder", "researcher", "reviewer":
		role = "worker"
	case "coordinator", "lead":
	default:
		return
	}
	a := capacity.Attempt{Worker: x.ID, Role: role, Generation: x.Epoch,
		GrantedNS: r.Clock.At().Sub(m.Created).Nanoseconds(), UntilNS: t.Now.Sub(m.Created).Nanoseconds(), Spans: spans}
	// A replay of one provider receipt, even on a different worker, cannot
	// contribute a second interval. Keep the financial record independent.
	receipt := fingerprint([]string{provider, r.Reference})
	t.exec(`INSERT INTO isa.observations(tenant,space,mission,revision,task,attempt,epoch,receipt,data)
  VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT DO NOTHING`,
		t.Tenant, t.Space, m.ID, m.Revision, x.ID, x.Attempt, x.Epoch, receipt, a)
}

type Activity struct {
	Revision int              `json:"revision"`
	Status   string           `json:"status"`
	Settled  int              `json:"settledAttempts"`
	Recorded int              `json:"recordedAttempts"`
	Summary  capacity.Summary `json:"summary"`
}
type Intervals struct {
	Revision int                   `json:"revision"`
	Window   capacity.Window       `json:"window"`
	Items    []capacity.Assignment `json:"items"`
	Next     string                `json:"next,omitempty"`
}

func (t *Tx) activityWindow(m Mission) (capacity.Window, error) {
	if m.Withheld >= m.Revision || !t.sourcesClear(m) {
		return capacity.Window{}, ErrMissing
	}
	end := t.Now
	if m.Terminal() {
		end = m.Updated
	}
	duration := min(max(time.Nanosecond, end.Sub(m.Created)), 24*time.Hour)
	return capacity.Window{
		Owner:  capacity.Owner{Tenant: t.Tenant, Workspace: t.Space, Principal: m.Owner, Mission: m.ID},
		Target: 25000, DurationNS: duration.Nanoseconds(), MaxGapNS: observed.MaxGap.Nanoseconds(), Assignments: t.counts(m).Total,
	}, t.failure
}

// Include every assignment, even one with no observed output. Each row is
// bounded to one task's attempts. A revision or an owner cannot be supplied
// independently of the authorized mission.
func (t *Tx) eachAssignment(m Mission, w capacity.Window, after string, limit int, add func(capacity.Assignment) error) error {
	rows, err := t.db.Query(t.ctx, `WITH selected AS (
   SELECT id FROM isa.tasks WHERE mission=$1 AND task_revision=$2 AND id>$3 ORDER BY id LIMIT $4
  )
  SELECT s.id,coalesce(jsonb_agg(o.data ORDER BY o.epoch) FILTER (WHERE o.epoch IS NOT NULL),'[]'::jsonb)
  FROM selected s LEFT JOIN isa.observations o ON o.mission=$1 AND o.revision=$2 AND o.task=s.id
  GROUP BY s.id ORDER BY s.id`, m.ID, m.Revision, after, limit)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		a := capacity.Assignment{Owner: w.Owner}
		if err := rows.Scan(&a.ID, &a.Attempts); err != nil {
			return err
		}
		if err := add(a); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (t *Tx) Activity(m Mission) (Activity, error) {
	var result Activity
	w, err := t.activityWindow(m)
	if err != nil {
		return result, err
	}
	ledger, err := capacity.New(w)
	if err != nil {
		return result, ErrInvalid
	}
	result.Status = "observed_streams_only"
	result.Revision = m.Revision
	t.read(`SELECT count(*) FROM isa.expenses e JOIN isa.exposures x ON x.tenant=e.tenant AND x.space=e.space AND x.id=e.id
  WHERE e.mission=$1 AND (x.data->>'revision')::int=$2 AND e.data->>'state'='settled'`, &result.Settled, m.ID, m.Revision)
	if t.failure != nil {
		return result, t.failure
	}
	err = t.eachAssignment(m, w, "", w.Assignments+1, func(a capacity.Assignment) error {
		result.Recorded += len(a.Attempts)
		return ledger.Add(a)
	})
	if err != nil {
		return result, err
	}
	result.Summary, err = ledger.Summarize(false)
	return result, err
}

func (t *Tx) Intervals(m Mission, after string) (Intervals, error) {
	var res Intervals
	if !t.Actor.Security() && m.Owner != t.Actor.ID {
		return res, ErrDenied
	}
	if !m.Terminal() {
		return res, ErrConflict
	}
	window, err := t.activityWindow(m)
	if err != nil {
		return res, err
	}
	if after != "" {
		var mark Task
		if !t.get("tasks", after, &mark) || mark.Mission != m.ID || mark.Revision != m.Revision {
			return res, ErrMissing
		}
	}
	res.Window = window
	res.Revision = m.Revision
	const limit = 64
	err = t.eachAssignment(m, window, after, limit+1, func(a capacity.Assignment) error {
		if len(res.Items) == limit {
			res.Next = res.Items[limit-1].ID
			return nil
		}
		res.Items = append(res.Items, a)
		return nil
	})
	return res, err
}
