package core

import (
	"fmt"
	"strings"
	"time"
)

// ToolAudience measures approved dispatches. A failed transfer can still
// have a valid request seal. Never call this evidence of model reasoning.
type ToolAudience struct {
	Role     string    `json:"role"`
	Provider string    `json:"provider"`
	Requests int       `json:"requests"`
	First    time.Time `json:"first"`
	Last     time.Time `json:"last"`
}

type ToolAudit struct {
	Replies    []CheckReply   `json:"replies,omitempty"`
	MoreChecks bool           `json:"moreChecks,omitempty"`
	CrossCheck *CrossCheck    `json:"crossCheck,omitempty"`
	Key        string         `json:"key"`
	ID         string         `json:"id"`
	Attempts   int            `json:"attempts"`
	Requester  string         `json:"requester,omitempty"`
	State      string         `json:"state"`
	Counts     *ToolFact      `json:"counts,omitempty"`
	Requests   int            `json:"requests"`
	Audience   []ToolAudience `json:"audience"`
}

// Start from the result index. Project the immutable provider and the
// receiving role only for exact rows from this visible revision.
const toolRecipients = `SELECT jsonb_build_object(
 'role',x.role,'provider',e.provider,'requests',count(*),
 'first',min(r.approved_at),'last',max(r.approved_at))
 FROM ensemble.tool_inclusions link
 CROSS JOIN LATERAL (
     SELECT id,approved_at FROM ensemble.model_requests
     WHERE (tenant,space,id)=($1,$2,link.attempt) AND data->'tools' @> $5::jsonb OFFSET 0
 ) r
 CROSS JOIN LATERAL (
     SELECT data->>'provider' provider,data->>'task' task FROM ensemble.exposures
     WHERE (tenant,space,id)=($1,$2,r.id) AND for_mission=$3 AND for_revision=$4 OFFSET 0
 ) e
 CROSS JOIN LATERAL (
     SELECT data->>'role' role FROM ensemble.tasks
     WHERE (tenant,space,id)=($1,$2,e.task) AND mission=$3 AND task_revision=$4 OFFSET 0
 ) x
 WHERE (link.tenant,link.space,link.artifact)=($1,$2,$6)
 GROUP BY x.role,e.provider ORDER BY x.role,e.provider`

func (t *Tx) ToolAudits(m Mission) ([]ToolAudit, error) {
	if !t.Actor.Security() {
		return nil, ErrDenied
	}
	if m.Withheld >= m.Revision || !t.sourcesClear(m) {
		return nil, ErrMissing
	}
	rows := make([]ToolAudit, 0, len(m.Tools))
	for _, g := range m.Tools {
		row := ToolAudit{Key: g.Key, ID: g.ID, Attempts: g.Attempts, State: "unused", Audience: []ToolAudience{}}
		if g.Revision == m.Revision {
			row.State = "requested"
			row.Requester = g.RequesterRole
			if c := m.CrossCheck; c != nil && c.Tool == g.ID && c.Revision == m.Revision {
				row.CrossCheck = t.checkStatus(c)
			}
			if g.Result != "" {
				var a Artifact
				if !t.get("artifacts", g.Result, &a) {
					return nil, ErrMissing
				}
				f, ok := m.fact(a)
				if !ok {
					return nil, ErrDenied
				}
				row.State, row.Counts = "returned", &f
				if err := t.checkReplies(m, &row); err != nil {
					return nil, err
				}
				row.Audience = list[ToolAudience](t, toolRecipients, t.Tenant, t.Space, m.ID, m.Revision, []ToolRead{f.Receipt()}, f.Artifact)
				for _, who := range row.Audience {
					row.Requests += who.Requests
				}
			}
		}
		rows = append(rows, row)
	}
	return rows, t.failure
}

func (t *Tx) toolAnswer(m Mission) (string, []string) {
	rows, err := t.ToolAudits(m)
	if err != nil {
		return "The tool records are unavailable.", nil
	}
	if len(rows) == 0 {
		return "No optional analysis tool was granted to this mission. Protected checks are recorded separately.", nil
	}
	var lines, refs []string
	for _, row := range rows {
		if row.CrossCheck != nil {
			lines = append(lines, row.CrossCheck.explanation())
			if row.CrossCheck.State == "shared" {
				if len(row.Replies) > 0 {
					lines = append(lines, "Other teams have accepted this request. Open Inspect model requests on this mission to check the latest comparisons.")
				} else {
					lines = append(lines, "I found no current acceptances.")
				}
			}
		}
		if row.State == "unused" {
			lines = append(lines, row.Key+" was permitted and unused this revision.")
			continue
		}
		if row.Counts == nil {
			lines = append(lines, row.Requester+" requested "+row.Key+". No counts were accepted this revision.")
			continue
		}
		lines = append(lines, fmt.Sprintf("The %s requested %s.", row.Requester, row.Counts.Body))
		refs = append(refs, row.Counts.Artifact)
		if row.Requests == 0 {
			lines = append(lines, "No approved request includes this result in the analysis field yet.")
			continue
		}
		for _, who := range row.Audience {
			noun := "requests"
			if who.Requests == 1 {
				noun = "request"
			}
			lines = append(lines, fmt.Sprintf("%s · %s · %d approved %s", who.Provider, who.Role, who.Requests, noun))
		}
	}
	if len(refs) > 0 {
		lines = append(lines, "Only complete counts in the analysis field are counted. Approval does not prove receipt or use by a model.")
	}
	return strings.Join(lines, "\n"), refs
}
