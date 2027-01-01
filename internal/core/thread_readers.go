package core

import (
	"slices"
	"time"
)

// ThreadReader describes independent grounds for reading. For example,
// removing participation leaves any logged administrator access intact.
type ThreadReader struct {
	ID            string   `json:"id"`
	Participant   bool     `json:"participant,omitempty"`
	Administrator bool     `json:"administrator,omitempty"`
	Reviews       []Review `json:"reviews,omitempty"`
}
type ThreadAccess struct {
	Thread     string         `json:"thread"`
	Revision   int            `json:"revision"`
	AsOf       time.Time      `json:"asOf"`
	NextExpiry *time.Time     `json:"nextExpiry,omitempty"`
	Readers    []ThreadReader `json:"readers"`
}
type ReaderQuery struct {
	Thread  string `json:"thread"`
	Purpose string `json:"purpose,omitempty"`
}

// ThreadReaders is an audited projection, not a capability. A read of
// the discussion still checks membership, purpose and expiry at that time.
func (t *Tx) ThreadReaders(q ReaderQuery) (ThreadAccess, error) {
	if !t.Actor.Admin() {
		return ThreadAccess{}, ErrDenied
	}
	if !ValidID(q.Thread) || q.Purpose != "" && !validText(q.Purpose, 180) {
		return ThreadAccess{}, ErrInvalid
	}
	var th Thread
	if !t.get("threads", q.Thread, &th) || !th.Private || !t.inspect(th, q.Purpose, "readers") {
		return ThreadAccess{}, ErrMissing
	}
	out := ThreadAccess{Thread: th.ID, Revision: th.Revision, AsOf: t.Now, Readers: []ThreadReader{}}
	// Include every live grant, not just the first page of the oversight inbox.
	byID := map[string][]Review{}
	for _, r := range list[Review](t, `SELECT data FROM ensemble.reviews
  WHERE tenant=$1 AND space=$2 AND topic_id=$3 AND valid_until>$4 ORDER BY valid_until,id`, t.Tenant, t.Space, th.ID, t.Now) {
		if r.Thread != th.ID || !r.Expires.After(t.Now) {
			return ThreadAccess{}, ErrConflict
		}
		byID[r.Reviewer] = append(byID[r.Reviewer], r)
	}
	for _, m := range t.Members() {
		if m.Suspended || m.Disabled || !m.human() {
			continue
		}
		reader := ThreadReader{ID: m.ID, Participant: slices.Contains(th.Members, m.ID), Administrator: m.Admin()}
		if m.Role == "security" {
			reader.Reviews = byID[m.ID]
			for _, r := range reader.Reviews {
				if out.NextExpiry == nil || r.Expires.Before(*out.NextExpiry) {
					out.NextExpiry = &r.Expires
				}
			}
		}
		if reader.Participant || reader.Administrator || len(reader.Reviews) > 0 {
			out.Readers = append(out.Readers, reader)
		}
	}
	if t.failure != nil {
		return ThreadAccess{}, t.failure
	}
	t.record(Event{Kind: "private.readers_reviewed", Private: true, Subject: th.ID})
	return out, t.failure
}
