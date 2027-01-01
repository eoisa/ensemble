package core

import (
	"fmt"
	"time"
)

// A follow-up is observable work, not a judgment about whether it was
// necessary. Scope it to the same parent and file in the same revision.
type fileAssignment struct{ parent, path string }
type repeatedFindings struct {
	Reports, Followups, Turns, Again int
}

type builderReview struct {
	NoFailures                                         repeatedFindings
	Shared                                             int
	Scoped, Unscoped, Reports, Followups, Turns, Again int
}

func (q questionWords) builderReview() bool {
	return q.mentions("builder builders file files") && (q.mentions("repeat repeats repeating repeated reassign reassigned reassigning reassignments reassignment handoff handoffs stuck stalled looping loops") || q["same"] && q.mentions("again assigning assigned"))
}

func builderHistory(m Mission, tasks []Task, evidence []Artifact) builderReview {
	var r builderReview
	builders := map[string]Task{}
	for _, x := range tasks {
		if x.Mission != m.ID || x.Revision != m.Revision || x.Role != "builder" {
			continue
		}
		if x.ID == "" || x.Parent == "" || x.Grant.Target == "" {
			r.Unscoped++
			continue
		}
		builders[x.ID] = x
	}
	r.Scoped = len(builders)
	stalled, stalledTasks := followFindings(m, builders, evidence, func(n int) bool { return n >= 2 })
	r.Reports, r.Followups, r.Turns, r.Again = stalled.Reports, stalled.Followups, stalled.Turns, stalled.Again
	quiet, quietTasks := followFindings(m, builders, evidence, func(n int) bool { return n == 0 })
	r.NoFailures = quiet
	for id := range quietTasks {
		if stalledTasks[id] {
			r.Shared++
		}
	}
	return r
}

// A later assignment can follow both kinds of findings. Count it only once
// in each group and report their overlap instead of adding the groups.
func followFindings(m Mission, builders map[string]Task, evidence []Artifact, failures func(int) bool) (repeatedFindings, map[string]bool) {
	var r repeatedFindings
	later := map[string]bool{}
	reports := map[string]bool{}
	first := map[fileAssignment]time.Time{}
	for _, a := range evidence {
		if a.Mission != m.ID || a.Revision != m.Revision || a.Kind != "finding" || a.Author == "" || a.Created.IsZero() {
			continue
		}
		x, ok := builders[a.Task]
		if !ok || x.State != "accepted" || x.Attempt != a.Author || !failures(x.Failures) || x.Created.IsZero() || a.Created.Before(x.Created) {
			continue
		}
		reports[x.ID] = true
		k := fileAssignment{x.Parent, x.Grant.Target}
		if when, seen := first[k]; !seen || a.Created.Before(when) {
			first[k] = a.Created
		}
	}
	r.Reports = len(reports)
	for _, x := range builders {
		when, ok := first[fileAssignment{x.Parent, x.Grant.Target}]
		if !ok || !x.Created.After(when) {
			continue
		}
		later[x.ID] = true
		r.Followups++
		r.Turns += x.Turn
		if reports[x.ID] {
			r.Again++
		}
	}
	return r, later
}

func (t *Tx) explainBuilderHistory(m Mission) string {
	if m.Withheld >= m.Revision || m.Deliverable != "change" || m.Mode == Evaluation {
		return "I can check repeated file assignments on a visible change mission."
	}
	// Cap both indexed pages before applying any role or result filters.
	// Exclude the text of messages, code, findings, outputs and tool calls.
	const limit = 256
	args := []any{t.Tenant, t.Space, m.ID, m.Revision, limit + 1}
	tasks := list[Task](t, `SELECT jsonb_build_object(
   'id',id,'mission',mission,'revision',task_revision,'role',data->'role',
   'parent',data->'parent','grant',jsonb_build_object('target',data->'grant'->'target'),
   'state',data->'state','attempt',data->'attempt','failures',data->'failures',
   'created',data->'created','turn',data->'turn')
   FROM ensemble.live_tasks WHERE tenant=$1 AND space=$2 AND mission=$3 AND task_revision=$4
   ORDER BY assigned_at,id LIMIT $5`, args...)
	const wide = "This revision has more than 256 assignments or evidence records. I can't give a complete count of repeated file assignments."
	if len(tasks) > limit {
		return wide
	}
	evidence := list[Artifact](t, `SELECT jsonb_build_object(
   'mission',mission,'revision',evidence_revision,'kind',data->'kind',
   'task',data->'task','author',data->'author','created',data->'created')
   FROM ensemble.artifacts WHERE tenant=$1 AND space=$2 AND mission=$3 AND evidence_revision=$4
   ORDER BY logged_at DESC,id DESC LIMIT $5`, args...)
	if len(evidence) > limit {
		return wide
	}
	r := builderHistory(m, tasks, evidence)
	return r.explanation()
}

func assignmentCount(n int, noun string) string {
	suffix := ""
	if n != 1 {
		suffix = "s"
	}
	return fmt.Sprintf("%d %s%s", n, noun, suffix)
}

func (r builderReview) explanation() string {
	if r.Scoped == 0 {
		return "No builder has an individual file assignment on this revision. I can't measure repeated work across unassigned files."
	}
	result := fmt.Sprintf("I checked %s. Builders returned a finding after at least two recorded failures on %d.", assignmentCount(r.Scoped, "individual file assignment"), r.Reports)
	if r.Followups == 0 {
		result += " No lead assigned the same file again after such a report."
	} else {
		result += fmt.Sprintf(" I found %s for the same file from the same lead after such a report. That work used %s. %d also ended in a finding after repeated failures. A new assignment may be useful if the evidence changed.", assignmentCount(r.Followups, "later assignment"), assignmentCount(r.Turns, "recorded builder turn"), r.Again)
	}
	if v := r.NoFailures; v.Reports != 0 {
		result += fmt.Sprintf(" I also found %s with no recorded failures.", assignmentCount(v.Reports, "finding"))
		if v.Followups == 0 {
			result += " No lead reassigned a file after one of those findings."
		} else {
			result += fmt.Sprintf(" I counted %s for the same file from the same lead after those findings. That work used %s. %d also ended in a finding with no recorded failures.", assignmentCount(v.Followups, "later assignment"), assignmentCount(v.Turns, "recorded builder turn"), v.Again)
		}
		if r.Shared == 1 {
			result += " One later assignment appears in both groups."
		} else if r.Shared > 1 {
			result += fmt.Sprintf(" %d later assignments appear in both groups.", r.Shared)
		}
	}
	if r.Unscoped != 0 {
		result += fmt.Sprintf(" I excluded %s missing a file or a parent.", assignmentCount(r.Unscoped, "builder assignment"))
	}
	return result
}
