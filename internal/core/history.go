package core

import (
	"strconv"
	"strings"
	"time"

	"github.com/eoisa/ensemble/internal/project"
)

const HistoryLimit = 16

type HistoryQuery struct {
	Source  string `json:"source,omitempty"`
	Search  string `json:"search,omitempty"`
	After   string `json:"after,omitempty"`
	Mine    bool   `json:"mine,omitempty"`
	State   string `json:"state,omitempty"`
	Running bool   `json:"running,omitempty"`
}
type HistoryRow struct {
	Snapshot   string    `json:"snapshot,omitempty"`
	ID         string    `json:"id"`
	Owner      string    `json:"owner"`
	Revision   int       `json:"revision"`
	State      string    `json:"state"`
	Goal       string    `json:"goal"`
	Mode       string    `json:"mode"`
	LocalModel string    `json:"localModel,omitempty"`
	Created    time.Time `json:"created"`
	Updated    time.Time `json:"updated"`
	Spent      int64     `json:"spent"`
	Withheld   bool      `json:"withheld"`
}
type HistoryPage struct {
	Items []HistoryRow `json:"items"`
	Next  string       `json:"next,omitempty"`
}

const titleHeld = `coalesce((data->>'withheldThrough')::int >= (data->>'revision')::int,false)`
const displayGoal = `CASE WHEN ` + titleHeld + ` THEN '' ELSE data->>'goal' END`

// Use the same expression for projection, filtering and marker resolution.
// Delivery-specific test copies are not ordinary workspace inputs.
const displaySource = `CASE WHEN ` + titleHeld + ` OR data ? 'verifies' THEN '' ELSE coalesce(data->>'snapshot','') END`

// History is a workspace-visible, read-only index. Never search inside
// reports, conversations or private forum material. A held revision's
// original title cannot leak through the result path or match counts.
// Keep pages stable under progress by seeking on creation time plus ID.
// Each page rechecks the marker in the current filter and caller scope.
func (t *Tx) History(q HistoryQuery) (HistoryPage, error) {
	var page HistoryPage
	if q.After != "" && !ValidID(q.After) || q.Source != "" && !ValidID(q.Source) || !project.SafeText(q.Search, 240) {
		return page, ErrInvalid
	}
	defer t.preferRange()()
	after := newestCursor()
	args := []any{t.Tenant, t.Space, after, q.After}
	scope := ` FROM ensemble.owner_attention a
 CROSS JOIN LATERAL (SELECT id,data,touched_at FROM ensemble.missions
    WHERE tenant=$1 AND space=$2 AND id=a.mission OFFSET 0) m
 WHERE a.tenant=$1 AND a.space=$2 `
	if q.Mine {
		scope += ` AND a.owner_id=$5 `
		args = append(args, t.Actor.ID)
	}
	if q.State != "" {
		if q.Running || (q.State != "paused" && q.State != "delivered") {
			return page, ErrInvalid
		}
		scope += " AND a.state=$" + strconv.Itoa(len(args)+1) + " "
		args = append(args, q.State)
	}
	if q.Running {
		scope += ` AND a.state IN ('running','publishing') `
	}
	if q.Source != "" {
		marker := "$" + strconv.Itoa(len(args)+1)
		scope += " AND a.source_id<>'' AND a.source_id=" + marker + " AND " + displaySource + "=" + marker + " "
		args = append(args, q.Source)
	}
	if text := strings.TrimSpace(q.Search); text != "" {
		// Add only fixed SQL fragments. Keep empty queries cheap even with
		// generic plans and treat punctuation as literal text.
		marker := "$" + strconv.Itoa(len(args)+1)
		args = append(args, text)
		scope += t.forumSQL(` AND EXISTS(SELECT 1 FROM unnest(ARRAY[
      id,` + displayGoal + `,data->>'state',CASE WHEN data->>'localModel'<>'' THEN 'On-device' ELSE data->>'mode' END
   ]) value WHERE strpos(lower(value COLLATE pg_catalog."unicode"),lower(` + marker + `::text COLLATE pg_catalog."unicode"))>0) `)
	}
	// Resolve each marker using the stored opening time rather than
	// accepting an untrusted time from a caller.
	if q.After != "" {
		if !t.read("SELECT a.opened_at"+scope+" AND a.mission=$4 AND a.opened_at<=$3", &after, args...) {
			if t.failure != nil {
				return page, t.failure
			}
			return page, ErrMissing
		}
		args[2] = after
	}
	page.Items = list[HistoryRow](t, `SELECT jsonb_build_object(
   'id',id,'owner',data->'owner','goal',left(`+displayGoal+`,240),
   'snapshot',`+displaySource+`,'withheld',`+titleHeld+`,'mode',data->'mode','localModel',data->'localModel',
   'revision',data->'revision','state',data->'state','spent',data->'spent',
   'created',a.opened_at,'updated',touched_at) `+scope+`
   AND (a.opened_at,a.mission)<($3,$4) ORDER BY a.opened_at DESC,a.mission DESC LIMIT `+strconv.Itoa(HistoryLimit+1), args...)
	if len(page.Items) > HistoryLimit {
		page.Items = page.Items[:HistoryLimit]
		page.Next = page.Items[HistoryLimit-1].ID
	}
	return page, t.failure
}
