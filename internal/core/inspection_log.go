package core

import (
	"strconv"
	"time"
)

// A workspace log contains pointers to individual inspections. Reading
// their reasons or case grants still takes a separate, logged thread read.
type InspectionLogQuery struct {
	Purpose string `json:"purpose"`
	Before  string `json:"before,omitempty"`
	Viewers bool   `json:"viewers,omitempty"`
}
type InspectionLogItem struct {
	Record string    `json:"record"`
	At     time.Time `json:"at"`
	Actor  string    `json:"actor"`
	Thread string    `json:"thread,omitempty"`
	Action string    `json:"action,omitempty"`
	Access string    `json:"access"`
}
type InspectionLogPage struct {
	AsOf    time.Time           `json:"asOf"`
	Viewers bool                `json:"viewers"`
	Items   []InspectionLogItem `json:"items"`
	Next    string              `json:"next,omitempty"`
}

// Only the projected fields reach the reader. Historical receipts may
// lack structured metadata. Do not infer a role from a present membership,
// look up past threads, or copy text out of a purpose to fill a gap.
const inspectionLogRows = `SELECT jsonb_build_object(
    'seq',seq, 'at',data->'at', 'actor',data->'actor', 'thread',inspection_topic,
    'action',data->'inspection'->'action',
    'access',CASE
        WHEN data->'inspection'->>'role'='admin' THEN
            CASE WHEN data->'inspection'->>'participant'='true' THEN 'participant_admin' ELSE 'admin' END
        WHEN data->'inspection'->>'role'='security' AND data->'inspection' ? 'grant' THEN 'case'
        ELSE 'unknown' END)
 FROM ensemble.events WHERE tenant=$1 AND space=$2 AND mission='' AND data ? 'private'
 AND seq<$3 AND data->>'kind'=`
const inspectionLogOrder = ` ORDER BY seq DESC LIMIT $4`

func inspectionLogQuery(viewers bool) string {
	if viewers {
		return inspectionLogRows + `'private.log_read'` + inspectionLogOrder
	}
	return inspectionLogRows + `'private.inspected'` + inspectionLogOrder
}

type inspectionLogRow struct {
	InspectionLogItem
	Seq int64 `json:"seq"`
}

func (t *Tx) InspectionLog(q InspectionLogQuery) (InspectionLogPage, error) {
	if !t.Actor.Admin() {
		return InspectionLogPage{}, ErrDenied
	}
	if !validText(q.Purpose, 180) {
		return InspectionLogPage{}, ErrInvalid
	}
	before, err := inspectionCursor(q.Before)
	if err != nil {
		return InspectionLogPage{}, err
	}
	action := "log"
	if q.Viewers {
		action = "viewers"
	}
	t.record(Event{Kind: "private.log_read", Private: true, Detail: q.Purpose,
		Inspection: &Inspection{Role: t.Actor.Role, Action: action}})
	fence := t.Head()
	if before > 0 {
		fence = min(fence, before)
	}
	rows := list[inspectionLogRow](t, inspectionLogQuery(q.Viewers), t.Tenant, t.Space, fence, InspectionLimit+1)
	result := InspectionLogPage{AsOf: t.Now, Viewers: q.Viewers, Items: make([]InspectionLogItem, 0, min(len(rows), InspectionLimit))}
	for _, row := range rows {
		if row.Seq <= 0 || row.Seq >= fence || row.At.IsZero() || row.Actor == "" ||
			q.Viewers && row.Thread != "" || row.Thread != "" && !ValidID(row.Thread) {
			return InspectionLogPage{}, ErrConflict
		}
		if len(result.Items) == InspectionLimit {
			result.Next = strconv.FormatInt(fence, 10)
			break
		}
		row.Record = strconv.FormatInt(row.Seq, 10)
		result.Items = append(result.Items, row.InspectionLogItem)
		fence = row.Seq
	}
	return result, t.failure
}

func inspectionCursor(before string) (int64, error) {
	if before == "" {
		return 0, nil
	}
	n, err := strconv.ParseInt(before, 10, 64)
	if err != nil || n < 1 || strconv.FormatInt(n, 10) != before {
		return 0, ErrInvalid
	}
	return n, nil
}

// The general audit feed loads in the background. Keep a marker there,
// never the free-text justification, grant or case. Only administrators
// see the workspace ordinal. Security reviewers have a different sequence.
type AuditItem struct {
	Event
	Record string `json:"record,omitempty"`
}

func inspectionKind(kind string) bool {
	switch kind {
	case "private.log_read", "private.inspected", "private.review_granted", "private.review_revoked":
		return true
	}
	return false
}

func (t *Tx) AuditPreview(events []Event) []AuditItem {
	out := make([]AuditItem, len(events))
	for i, e := range events {
		if inspectionKind(e.Kind) {
			if t.Actor.Admin() && e.Private && e.Mission == "" {
				out[i].Record = strconv.FormatInt(e.Seq, 10)
			}
			e.Detail = "Restricted access record"
			e.Inspection = nil
			e.Subject = ""
		}
		out[i].Event = e
	}
	return out
}

type InspectionRecordQuery struct {
	Record  string `json:"record"`
	Purpose string `json:"purpose"`
}
type InspectionRecord struct {
	Record string    `json:"record"`
	AsOf   time.Time `json:"asOf"`
	Entry  Event     `json:"entry"`
}

// This is an exact read of a private access receipt. It cannot retrieve
// general workspace events or replace reader checks for thread history.
func (t *Tx) InspectionRecord(q InspectionRecordQuery) (InspectionRecord, error) {
	var out InspectionRecord
	if !t.Actor.Admin() {
		return out, ErrDenied
	}
	seq, err := inspectionCursor(q.Record)
	if err != nil || seq < 1 || !validText(q.Purpose, 180) {
		return out, ErrInvalid
	}
	var e Event
	if !t.read(`SELECT data FROM ensemble.events WHERE tenant=$1 AND space=$2 AND seq=$3 AND mission='' AND data ? 'private'`,
		&e, t.Tenant, t.Space, seq) || e.Seq != seq || e.Mission != "" || !e.Private || !inspectionKind(e.Kind) {
		return out, ErrMissing
	}
	if e.Kind == "private.inspected" {
		var th Thread
		if !ValidID(e.Subject) || !t.get("threads", e.Subject, &th) || !th.Private || !t.inspectTarget(th, q.Purpose, "receipt", q.Record) {
			return out, ErrMissing
		}
	} else {
		t.record(Event{Kind: "private.log_read", Subject: q.Record, Private: true, Detail: q.Purpose,
			Inspection: &Inspection{Role: t.Actor.Role, Action: "receipt"}})
	}
	return InspectionRecord{q.Record, t.Now, e}, t.failure
}
