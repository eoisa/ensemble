package core

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/eoisa/ensemble/internal/fixture"
)

// Question is an informational turn. No text on this path is interpreted as a
// command, assigned to a worker, or transmitted to a model.
type Question struct {
	Since    string `json:"since,omitempty"`
	snapshot *questionSnapshot
	Text     string `json:"text"`
	Revision int    `json:"revision"`
}

func (t *Tx) checkQuestion(id string, q Question) (Mission, error) {
	m, err := t.Mission(id)
	if err != nil {
		return Mission{}, err
	}
	if !t.canControl(m) || t.Actor.Role == "service" {
		return Mission{}, ErrDenied
	}
	q.Text = strings.TrimSpace(q.Text)
	if !validText(q.Text, 2000) || q.Since != "" && q.Since != "last" && (!strings.HasPrefix(q.Since, "msg_") || !ValidID(q.Since)) {
		return Mission{}, ErrInvalid
	}
	if q.Revision != m.Revision {
		return Mission{}, ErrConflict
	}
	if m.Withheld >= m.Revision || !t.sourcesClear(m) {
		return Mission{}, ErrDenied
	}
	var count int
	t.read(`SELECT count(*) FROM (
 SELECT 1 FROM ensemble.messages WHERE tenant=$3 AND space=$4 AND mission=$1 AND message_kind='question'
 AND logged_at>$2 LIMIT 20) AS recent`, &count, id, t.Now.Add(-time.Minute), t.Tenant, t.Space)
	if count >= 20 {
		return Mission{}, ErrLimit
	}
	return m, t.failure
}
func (t *Tx) Ask(id string, q Question) (Receipt, error) {
	m, err := t.checkQuestion(id, q)
	if err != nil {
		return Receipt{}, err
	}
	q.Text = strings.TrimSpace(q.Text)
	answer, err := t.respond(m, q)
	if err != nil {
		return Receipt{}, err
	}
	t.say(m, t.Actor.ID, "question", q.Text)
	t.save("messages", answer.ID, answer, id)
	t.Event(id, "conversation.answer", answer.ID)
	return Receipt{ID: answer.ID, State: "answered"}, t.failure
}

func moneyText(n int64) string {
	return fmt.Sprintf("$%d.%s", n/Micro, fraction(n%Micro))
}
func fraction(n int64) string {
	x := strings.TrimRight(fmt.Sprintf("%06d", n), "0")
	for len(x) < 2 {
		x += "0"
	}
	return x
}
func excerpt(s string, size int) string {
	if len(s) <= size || len([]rune(s)) <= size {
		return s
	}
	return string([]rune(s)[:size]) + "…"
}

// The local record reader uses a small set of explicit question types. Facts
// are selected from the current revision, including original source IDs.
func (t *Tx) answer(m Mission, text string) (string, []string) {
	r, _ := t.takeReading(m, 0)
	return t.explain(m, text, nil, recordedAnswer{}, r)
}
func (t *Tx) explain(m Mission, text string, snapshot *questionSnapshot, before recordedAnswer, r reading) (string, []string) {
	words := terms(text)
	mentions := words.mentions
	var sections, refs []string
	remaining := words.remaining()
	if remaining {
		if summary := remainingWork(m, before, r, t.Now); summary != "" {
			sections = append(sections, summary)
		}
	}
	tools := mentions("tool tools wasi invocation invocations") || m.CrossCheck != nil && mentions("reproduced reproduction repeated repeat replicated replication agreed agree disagree disagreed") || len(m.Tools) > 0 && mentions("analysis counts inputs models recipients requests")
	if tools {
		info, links := t.toolAnswer(m)
		sections = append(sections, info)
		refs = append(refs, links...)
	}
	if words.activity() || words.capacity() || words.builderReview() {
		sections = append(sections, t.snapshotAnswer(m, text, snapshot))
	}
	if mentions("cost costs costing spent spend spending price budget reserved balance bill billed expensive money charge charges dollars") || words["left"] && !remaining {
		sections = append(sections, fmt.Sprintf("Spent %s. Reserved %s. The remaining mission budget is %s of %s.", moneyText(m.Spent), moneyText(m.Held), moneyText(max(0, m.Budget-m.Spent-m.Held)), moneyText(m.Budget)))
	}
	if mentions("agents agent workers roles delegated slots roster") || !remaining && mentions("assigned assignments task tasks working") ||
		!remaining && mentions("team") && (!words.publicationTopic() || mentions("size members many")) ||
		!tools && mentions("who") && !words.decisions() && !words.publicationTopic() {
		n := r.Counts
		waiting := n.Total - n.Accepted - n.Leased - n.Ready
		if m.State == "cancelled" || m.State == "archived" {
			waiting = 0
		}
		sections = append(sections, fmt.Sprintf("Of %d assignments, %d are accepted, %d hold a lease, %d are ready and %d are waiting for prerequisites or children. The ceiling is %d slots. A lease alone cannot prove active execution.", n.Total, n.Accepted, n.Leased, n.Ready, waiting, m.Slots))
	}
	stopped := m.State == "blocked" || m.State == "paused"
	decisions := words.decisionsFor(m) || remaining && (stopped || m.ScaleReview != nil && m.ScaleReview.Pending != "")
	if decisions {
		sections = append(sections, t.decisionAnswer(m))
	}
	if words.delivery(m) || remaining && (r.Delivery != "" || m.State == "publishing" || m.Repairing || m.Publish && m.Terminal()) {
		publication, evidence := t.publicationAnswer(m)
		sections = append(sections, publication)
		refs = append(refs, evidence...)
	}
	if mentions("assume assuming assumed assumption assumptions premise alternative alternatives hypothesis plan planning why approach rationale strategy") {
		if msg := t.currentAssumption(m); msg != nil {
			outcome := t.planOutcome(m, msg)
			sections = append(sections, msg.Assumption.summary(outcome != nil))
			if outcome != nil {
				sections = append(sections, outcome.summary())
				refs = append(refs, outcome.Patch, outcome.Verdict)
			}
			if msg.ObservationNote != "" {
				sections = append(sections, msg.ObservationNote)
				refs = append(refs, msg.Evidence...)
			}
		}
		plans := list[string](t, `SELECT data->>'text' FROM ensemble.messages WHERE tenant=$3 AND space=$4 AND mission=$1 AND
    message_revision=$2 AND message_kind NOT IN ('question','answer') AND message_kind IN ('plan','progress')
    ORDER BY logged_at DESC,id LIMIT 2`, m.ID, m.Revision, t.Tenant, t.Space)
		if len(plans) > 0 {
			slices.Reverse(plans)
			sections = append(sections, "From the lead’s plan\n"+excerpt(strings.Join(plans, "\n"), 1200))
		} else {
			sections = append(sections, "The lead has not recorded a plan yet.")
		}
	}
	checks := !words.repositoryChecks() && (words.verdicts() || mentions("test tests pass passed passing checks verify verified validation verifier evidence regression proof outcome outcomes verdict") || !tools && mentions("result results"))
	change := mentions("changed changes change edit edits fix fixed patch diff implementation files")
	extremes := mentions("highest lowest smallest largest maximum minimum best worst")
	measure := extremes || !tools && mentions("activation") || mentions("impact better improved improvement improve data baseline rate rates percentage cohort cohorts metric metrics hypothesis measure measured onboarding why") ||
		mentions("real live") && !words.publicationTopic()
	if m.Mode == Evaluation && m.Corpus != nil && (checks || change || measure || mentions("mismatch mismatches failure failures failed fail checked") || (!remaining || m.Terminal()) && mentions("jobs examples progress cases")) {
		summary := fmt.Sprintf("%d distinct jobs cover %d protected examples.", m.Corpus.Jobs, m.Corpus.Cases)
		if m.Tally != nil {
			summary = fmt.Sprintf("%d of %d jobs finished. %d of %d evaluated examples passed.", m.Tally.Jobs, m.Corpus.Jobs, m.Tally.Passed, m.Tally.Cases)
			if m.Tally.Passing < m.Tally.Jobs && m.State == "delivered" {
				page, err := t.Mismatches(m, "")
				if err == nil && len(page.Items) > 0 {
					first := page.Items[0]
					summary += fmt.Sprintf(" The first mismatch is in job %d with %d of %d passing. Inspect the remaining jobs under Evidence.", first.Number, first.Passed, first.Count)
				}
			}
		}
		if p := m.Partial; p != nil {
			summary += fmt.Sprintf(" The latest report covers %d additional cases across %d unfinished jobs. Their grades and activity are pending.", p.Cases, p.Jobs)
		}
		sections = append(sections, summary+" The test file and expected answers were fixed before this run. No product files were changed.")
		if m.State == "delivered" {
			refs = list[string](t, `SELECT id FROM ensemble.artifacts WHERE tenant=$1 AND space=$2 AND mission=$3 AND data->>'kind'='report' LIMIT 1`, t.Tenant, t.Space, m.ID)
		}
	} else if checks || change || measure {
		// Bound even a large team to a handful of current, attributable records.
		found, hasRates := false, false
		for _, kind := range []string{"patch", "finding", "verdict"} {
			if kind == "patch" && !change || kind == "finding" && !measure || kind == "verdict" && !checks && !change && !measure {
				continue
			}
			items := list[Artifact](t, `SELECT data FROM ensemble.artifacts WHERE mission=$1 AND
      (data->>'revision')::int=$2 AND data->>'kind'=$3
      AND ($4='' OR $3='finding' OR ($3='patch' AND id=$4) OR ($3='verdict' AND data->>'verifies'=$4))
      ORDER BY logged_at DESC,id DESC LIMIT 1`, m.ID, m.Revision, kind, m.Candidate)
			if kind == "finding" {
				items = list[Artifact](t, `SELECT data FROM ensemble.artifacts WHERE mission=$1 AND
        (data->>'revision')::int=$2 AND data->>'kind' IN ('finding','baseline')
        ORDER BY (data?'baseline') DESC,(data->>'kind'='baseline') DESC, (lower(data->>'title') LIKE '%baseline%') DESC,logged_at,id LIMIT 4`, m.ID, m.Revision)
				hasRates = len(items) > 0 && items[0].Baseline != nil
				if hasRates {
					items = slices.DeleteFunc(items, func(a Artifact) bool { return a.Baseline == nil })
				} else if len(items) > 2 {
					items = items[:2]
				}
			}
			if len(items) == 0 && kind == "verdict" && (checks || !hasRates) {
				sections = append(sections, "No independent verdict is recorded for this revision yet.")
			}
			for _, a := range items {
				found = true
				refs = append(refs, a.ID)
				label := a.Title
				body := a.Body
				if kind == "verdict" {
					body, _, _ = strings.Cut(body, " · checker ")
				}
				detail := excerpt(body, 550)
				if a.Baseline != nil {
					detail = body
					if extremes && a.RankedMeasurement() != body {
						detail = RateSummary(*a.Baseline)
					} else if len(body) > 750 {
						detail = fmt.Sprintf("%d measured groups. Open the linked record for the full rates and counts.", len(a.Baseline.Rates))
					}
				}
				if kind == "verdict" {
					if m.Repairing {
						label = "Previous change · " + label
					}
					if a.Passed {
						label += " · passed"
					} else {
						label += " · failed"
					}
				}
				if kind == "patch" {
					paths := []string{}
					for _, edit := range a.Edits {
						paths = append(paths, edit.Path)
					}
					detail = "Candidate files · " + strings.Join(paths, ", ") + ". The exact patch is under Evidence."
				}
				// Keep every citation but render identical observations only once.
				rendered := label + "\n" + detail
				if !slices.Contains(sections, rendered) {
					sections = append(sections, rendered)
				}
			}
		}
		if !found && m.Result != "" && !(decisions && stopped) {
			sections = append(sections, excerpt(m.Result, 450))
		}
		if m.Mode == Local && m.Snapshot == fixture.Source().ID && measure {
			sections = append(sections, "The local exercise measures a synthetic journey. It cannot establish a change in real activation.")
		}
	}
	if mentions("pause stop approve yes approval increase steer cancel resume authorize") {
		sections = append(sections, "This is a read-only question. Use the mission controls for changes. No action was taken.")
	}
	if len(sections) == 0 || !remaining && !(decisions && stopped) && mentions("status progress next now blocked blockers pending finished done") {
		status := fmt.Sprintf("Revision %d is %s.", m.Revision, m.State)
		if m.Result != "" {
			status += " " + excerpt(m.Result, 720)
		}
		if len(sections) == 0 {
			status += " I can look up the plan, team, budget, checks, changes and publication from this mission’s records."
		}
		sections = append([]string{status}, sections...)
	}
	return excerpt(strings.Join(sections, "\n\n"), 6000), uniqueReferences(refs)
}

func (q questionWords) decisions() bool {
	return q.mentions("approvals approval approve approved permission permissions increase increases decision decisions pending consent authorization authorized scale need attention")
}
func (q questionWords) publicationTopic() bool {
	return q.mentions("publish published publication github issue issues pr pull deploy deployed merged merge tracker branch ci repository correction corrections repair commit")
}
func (q questionWords) delivery(m Mission) bool {
	return q.publicationTopic() || m.Publish && q.mentions("checks failed failing failure failures tests test passed green status outcome outcomes blocked")
}

// Treat unqualified "checks" in a CI question as repository checks. A
// passing protected verdict may precede a failed repository check. Keep
// both histories available when the operator asks for both explicitly.
func (q questionWords) repositoryChecks() bool {
	return (q["ci"] || q.mentions("github repository") && q.mentions("checks check")) &&
		!q.mentions("independent internal protected checker verifier verdict verdicts attempts attempt")
}

func (q questionWords) verdicts() bool {
	return q.mentions("retry retries retried attempts attempt verdicts rejected discarded failures") || q.mentions("failed earlier previous compare comparison scores improvement regressions regressed") && q.mentions("change changes checks check tests test fix fixes patches patch")
}

// Show the sequence of protected checks, including failed attempts. Read
// the last sixteen patch/verdict records before filtering so a long gap in
// verdicts never turns this lookup into a scan of all evidence. Repository
// CI, agent comments and reports cannot manufacture a checker result.
func (t *Tx) recentVerdicts(m Mission) (string, []string) {
	records := orderedPage[recentCheck](t, recentChecksQuery, t.Tenant, t.Space, m.ID, m.Revision)
	scores := compareChecks(m, records).summary()
	if len(records) < 2 {
		return "", nil
	}
	slices.Reverse(records)
	var outcomes, refs []string
	for _, r := range records {
		label := "Failed"
		if r.Passed {
			label = "Passed"
		}
		if m.Candidate != "" && r.Verifies == m.Candidate && !m.Repairing {
			label += " (selected change)"
		}
		outcomes = append(outcomes, label)
		refs = append(refs, r.ID)
	}
	return fmt.Sprintf("Recent independent checks on revision %d, oldest first\n%s", m.Revision, strings.Join(outcomes, " → ")) + scores, refs
}
