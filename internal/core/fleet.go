package core

import (
	"context"
	"regexp"
	"time"
)

// A check-in is a scheduler sample. Never infer useful work, permissions
// or free capacity from it. All reported assignments belong to this scope.
type WorkerCheckin struct {
	ProcessRole ProcessRole `json:"processRole,omitempty"`
	Executor    string      `json:"executor"`
	PoolTag     string      `json:"poolTag"`
	Slots       int         `json:"slots"`
	Shared      bool        `json:"shared"`
	Assigned    int         `json:"assigned"`
	Seen        time.Time   `json:"seen"`
	Recent      bool        `json:"recent"`
}

type Fleet struct {
	SeparatePublisher bool            `json:"separatePublisher,omitempty"`
	PublisherSlots    int             `json:"publisherSlots,omitempty"`
	At                time.Time       `json:"at"`
	WindowSeconds     int             `json:"windowSeconds"`
	Recent            int             `json:"recent"`
	Quiet             int             `json:"quiet"`
	ExclusiveSlots    int             `json:"exclusiveSlots"`
	SharedSlots       int             `json:"sharedSlots"`
	Assigned          int             `json:"assigned"`
	Items             []WorkerCheckin `json:"items"`
	Next              string          `json:"next,omitempty"`
}

const MaxPoolSlots = 512
const MaxPolicySlots = 4096

var executorID = regexp.MustCompile("^executor_[a-f0-9]{32}$")

// ReportWorker only accepts a bound deployment. Derive the executor, login,
// sharing status and clock from the service, never a request body. This
// path does not change public cursors or wake any scheduler.
func (s *Store) ReportWorker(ctx context.Context, scope Scope, slots, assigned int) error {
	pin, ok := s.pins[scope]
	if s.process == APIProcess || !ok || !executorID.MatchString(s.executorFor(scope)) || s.poolTag == "" {
		return ErrDenied
	}
	if slots < 1 || slots > MaxPolicySlots || assigned < 0 || assigned > slots ||
		slots > MaxPoolSlots && (s.poolTag == "shared" || len(s.pins) != 1 || s.process == PublisherProcess) {
		return ErrInvalid
	}
	return s.system(ctx, scope, func(t *Tx) error {
		t.exec(`INSERT INTO isa.worker_checkins(tenant,space,executor,pool_tag,config_version,incarnation,slots,shared,assigned,process_role)
    VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
    ON CONFLICT(tenant,space,executor) DO UPDATE SET config_version=excluded.config_version,
     incarnation=excluded.incarnation,slots=excluded.slots,shared=excluded.shared,assigned=excluded.assigned,process_role=excluded.process_role`,
			scope.Tenant, scope.Space, t.executor, t.poolTag, pin.Version, pin.Incarnation, slots, len(s.pins) > 1, assigned, s.process)
		// Keep cleanup bounded even when a host returns after a long outage.
		t.exec(`DELETE FROM isa.worker_checkins WHERE tenant=$1 AND space=$2 AND executor IN (
     SELECT executor FROM isa.worker_checkins WHERE tenant=$1 AND space=$2 AND seen_at < $3::timestamptz - interval '10 minutes'
     ORDER BY seen_at LIMIT 16)`, scope.Tenant, scope.Space, t.Now)
		return t.failure
	})
}

// Reports expire from this view after ten minutes even when no process
// remains to delete them. Only samples in the latest 30 seconds contribute
// to the totals. Retired processes can still have a recent check-in.
func (t *Tx) Fleet(after string) (Fleet, error) {
	if !t.Actor.Security() {
		return Fleet{}, ErrDenied
	}
	if after != "" && !executorID.MatchString(after) {
		return Fleet{}, ErrInvalid
	}
	pin := t.pin()
	if t.failure != nil {
		return Fleet{}, t.failure
	}
	if pin.Pending {
		return Fleet{}, ErrRecovery
	}
	// Summary and page come from the same authorized snapshot. An opaque
	// executor cursor only orders results. It never names another workspace.
	var f Fleet
	t.read(`WITH visible AS MATERIALIZED (
   SELECT executor, pool_tag, process_role, slots, shared, assigned, seen_at, seen_at > $5::timestamptz - interval '30 seconds' AS recent
   FROM isa.worker_checkins
   WHERE tenant=$1 AND space=$2 AND config_version=$3 AND incarnation=$4
     AND seen_at > $5::timestamptz - interval '10 minutes' AND seen_at <= $5
  ), samples AS (SELECT * FROM visible WHERE executor>$6 ORDER BY executor LIMIT $7)
  SELECT jsonb_build_object(
   'recent',count(*) FILTER(WHERE recent),'quiet',count(*) FILTER(WHERE NOT recent),
   'exclusiveSlots',coalesce(sum(slots) FILTER(WHERE recent AND NOT shared AND process_role<>'publisher'),0),
   'publisherSlots',coalesce(sum(slots) FILTER(WHERE recent AND process_role='publisher'),0),
   'sharedSlots',coalesce(sum(slots) FILTER(WHERE recent AND shared),0),
   'assigned',coalesce(sum(assigned) FILTER(WHERE recent),0),
   'items',coalesce((SELECT jsonb_agg(jsonb_build_object('executor',executor,'poolTag',pool_tag,'processRole',process_role,
   'slots',slots,'assigned',assigned,'shared',shared,'seen',seen_at,'recent',recent) ORDER BY executor) FROM samples),'[]')
  ) FROM visible`, &f, t.Tenant, t.Space, pin.Version, pin.Incarnation, t.Now, after, ExecutorPageSize+1)
	f.SeparatePublisher = t.process == APIProcess
	f.At = t.Now
	f.WindowSeconds = 30
	if len(f.Items) > ExecutorPageSize {
		f.Items = f.Items[:ExecutorPageSize]
		f.Next = f.Items[len(f.Items)-1].Executor
	}
	return f, t.failure
}
