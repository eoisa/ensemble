package core

import (
	"strconv"
	"time"
)

// Inspection describes the authorizing path at the time of a privileged
// access. The caller-supplied purpose remains in Event.Detail. Historic
// events lacking this field cannot be attributed using today's roles.
type Inspection struct {
	Action         string  `json:"action"`
	Role           string  `json:"role"`
	Participant    bool    `json:"participant,omitempty"`
	Grant          *Review `json:"grant,omitempty"`
	ReviewedRecord string  `json:"reviewedRecord,omitempty"`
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

const inspectionRows = `SELECT data FROM ensemble.events
 WHERE tenant=$1 AND space=$2 AND inspection_topic=$3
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
	marker, err := inspectionCursor(q.Before)
	if err != nil {
		return InspectionPage{}, err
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
	for _, e := range rows {
		if !e.Private || e.Kind != "private.inspected" || e.Subject != th.ID {
			return InspectionPage{}, ErrConflict
		}
	}
	out := InspectionPage{Thread: th.ID, Revision: th.Revision, AsOf: t.Now, Items: rows}
	if len(rows) > InspectionLimit {
		out.Items = rows[:InspectionLimit]
		out.Next = strconv.FormatInt(rows[InspectionLimit-1].Seq, 10)
	}
	return out, t.failure
}
