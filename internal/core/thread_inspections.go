package core

import (
	"strconv"
	"time"
)

// Inspection describes the authorizing path at the time of a privileged
// access. The caller-supplied purpose remains in Event.Detail. Historic
// events lacking this field cannot be attributed using today's roles.
type Inspection struct {
	Action      string  `json:"action"`
	Role        string  `json:"role"`
	Participant bool    `json:"participant,omitempty"`
	Grant       *Review `json:"grant,omitempty"`
}

const InspectionLimit = 12

type InspectionQuery struct {
	Thread  string `json:"thread"`
	Purpose string `json:"purpose,omitempty"`
	Before  string `json:"before,omitempty"`
}

type InspectionPage struct {
	Revision int       `json:"revision"`
	Thread   string    `json:"thread"`
	AsOf     time.Time `json:"asOf"`
	Items    []Event   `json:"items"`
	Next     string    `json:"next,omitempty"`
}

const inspectionRows = `SELECT data FROM isa.events
 WHERE tenant=$1 AND space=$2 AND mission='' AND data ? 'private'
 AND inspection_topic=$3 AND data->>'kind'='private.inspected' AND data->>'subject'=$3
 AND seq<$4 ORDER BY seq DESC LIMIT $5`

// ThreadInspections is available to workspace administrators only. Each
// request also creates a receipt, excluded from its own page. Keyset
// pagination keeps later reads from displacing earlier inspections.
func (t *Tx) ThreadInspections(q InspectionQuery) (InspectionPage, error) {
	if !t.Actor.Admin() {
		return InspectionPage{}, ErrDenied
	}
	if !ValidID(q.Thread) || q.Purpose != "" && !validText(q.Purpose, 180) {
		return InspectionPage{}, ErrInvalid
	}
	var marker int64
	if q.Before != "" {
		n, err := strconv.ParseInt(q.Before, 10, 64)
		if err != nil || n < 1 || strconv.FormatInt(n, 10) != q.Before {
			return InspectionPage{}, ErrInvalid
		}
		marker = n
	}
	var th Thread
	if !t.get("threads", q.Thread, &th) || !th.Private || !t.inspect(th, q.Purpose, "history") {
		return InspectionPage{}, ErrMissing
	}
	before := t.Head()
	if marker > 0 {
		before = min(before, marker)
	}
	rows := list[Event](t, inspectionRows, t.Tenant, t.Space, th.ID, before, InspectionLimit+1)
	out := InspectionPage{Thread: th.ID, Revision: th.Revision, AsOf: t.Now, Items: rows}
	if len(rows) > InspectionLimit {
		out.Items = rows[:InspectionLimit]
		out.Next = strconv.FormatInt(rows[InspectionLimit-1].Seq, 10)
	}
	return out, t.failure
}
