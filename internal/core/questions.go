package core

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/eoisa/isa-harness/internal/fixture"
)

// Question is an informational turn. No text on this path is interpreted as a
// command, assigned to a worker, or transmitted to a model.
type Question struct {
	Text     string `json:"text"`
	Revision int    `json:"revision"`
}

func (t *Tx) Ask(id string, q Question) (Receipt, error) {
	m, err := t.Mission(id)
	if err != nil {
		return Receipt{}, err
	}
	if !t.canControl(m) || t.Actor.Role == "service" {
		return Receipt{}, ErrDenied
	}
	q.Text = strings.TrimSpace(q.Text)
	if !validText(q.Text, 2000) {
		return Receipt{}, ErrInvalid
	}
	if q.Revision != m.Revision {
		return Receipt{}, ErrConflict
	}
	if m.Withheld >= m.Revision || !t.sourcesClear(m) {
		return Receipt{}, ErrDenied
	}
	var count int
	t.read(`SELECT count(*) FROM isa.messages WHERE mission=$1 AND data->>'kind'='question'
 AND logged_at>$2`, &count, id, t.Now.Add(-time.Minute))
	if count >= 20 {
		return Receipt{}, ErrLimit
	}
	reply, refs := t.answer(m, q.Text)
	t.say(m, t.Actor.ID, "question", q.Text)
	answer := Message{Revision: m.Revision, ID: ID("msg"), Mission: id, Author: "lead", Kind: "answer", Text: reply, At: t.Now, Evidence: refs}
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
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	mentions := func(keys string) bool {
		for _, w := range strings.Fields(keys) {
			if slices.Contains(words, w) {
				return true
			}
		}
		return false
	}
	var sections, refs []string
	if mentions("cost costs costing spent spend spending price budget left reserved balance bill billed expensive money charge charges dollars") {
		sections = append(sections, fmt.Sprintf("Spent %s. Reserved %s. The remaining mission budget is %s of %s.", moneyText(m.Spent), moneyText(m.Held), moneyText(max(0, m.Budget-m.Spent-m.Held)), moneyText(m.Budget)))
	}
	if mentions("team agents agent workers assigned assignments task tasks who roles delegated working slots") {
		n := t.counts(m)
		waiting := n.Total - n.Accepted - n.Leased - n.Ready
		if m.State == "cancelled" || m.State == "archived" {
			waiting = 0
		}
		sections = append(sections, fmt.Sprintf("Of %d assignments, %d are accepted, %d hold a lease, %d are ready and %d are waiting for prerequisites or children. The ceiling is %d slots. A lease alone cannot prove active execution.", n.Total, n.Accepted, n.Leased, n.Ready, waiting, m.Slots))
	}
	if mentions("publish published publication github issue issues pr pull request deploy deployed merged merge tracker branch") {
		all := t.effects(m.ID)
		summary := "No publication has been recorded."
		if len(all) > 0 {
			steps := []string{}
			for _, step := range all {
				label := strings.ReplaceAll(strings.TrimLeft(step.Target, "0123456789-"), "-", " ")
				steps = append(steps, label+" "+step.State)
			}
			summary = "GitHub publication · " + strings.Join(steps, ", ") + "."
			if m.Mode == Local {
				summary = "Local simulation · " + strings.Join(steps, ", ") + ". No GitHub writes were sent."
			}
		}
		sections = append(sections, summary+" The harness cannot merge or deploy.")
	}
	if mentions("assumption assumptions plan planning why approach rationale strategy") {
		plans := list[string](t, `SELECT data->>'text' FROM isa.messages WHERE mission=$1 AND
    (data->>'revision')::int=$2 AND data->>'kind' IN ('plan','progress') ORDER BY logged_at DESC,id DESC LIMIT 2`, m.ID, m.Revision)
		if len(plans) > 0 {
			slices.Reverse(plans)
			sections = append(sections, "From the lead’s plan\n"+excerpt(strings.Join(plans, "\n"), 1200))
		} else {
			sections = append(sections, "The lead has not recorded a plan yet.")
		}
	}
	checks := mentions("test tests pass passed passing checks verify verified validation verifier evidence regression proof result results outcome outcomes")
	change := mentions("changed changes change edit edits fix fixed patch diff implementation files")
	extremes := mentions("highest lowest smallest largest maximum minimum best worst")
	measure := extremes || mentions("impact activation better improved improvement improve real live data baseline rate rates percentage cohort cohorts metric metrics hypothesis measure measured onboarding why")
	if m.Mode == Evaluation && m.Corpus != nil && (checks || change || measure || mentions("jobs mismatch mismatches failure failures failed fail examples progress cases checked")) {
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
			refs = list[string](t, `SELECT id FROM isa.artifacts WHERE tenant=$1 AND space=$2 AND mission=$3 AND data->>'kind'='report' LIMIT 1`, t.Tenant, t.Space, m.ID)
		}
	} else if checks || change || measure {
		// Bound even a large team to a handful of current, attributable records.
		found, hasRates := false, false
		for _, kind := range []string{"patch", "finding", "verdict"} {
			if kind == "patch" && !change || kind == "finding" && !measure || kind == "verdict" && !checks && !change && !measure {
				continue
			}
			items := list[Artifact](t, `SELECT data FROM isa.artifacts WHERE mission=$1 AND
      (data->>'revision')::int=$2 AND data->>'kind'=$3
      AND ($4='' OR $3='finding' OR ($3='patch' AND id=$4) OR ($3='verdict' AND data->>'verifies'=$4))
      ORDER BY logged_at DESC,id DESC LIMIT 1`, m.ID, m.Revision, kind, m.Candidate)
			if kind == "finding" {
				items = list[Artifact](t, `SELECT data FROM isa.artifacts WHERE mission=$1 AND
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
				sections = append(sections, label+"\n"+detail)
			}
		}
		if !found && m.Result != "" {
			sections = append(sections, excerpt(m.Result, 450))
		}
		if m.Mode == Local && m.Snapshot == fixture.Source().ID && measure {
			sections = append(sections, "The local exercise measures a synthetic journey. It cannot establish a change in real activation.")
		}
	}
	if mentions("pause stop approve yes approval increase steer cancel resume authorize") {
		sections = append(sections, "This is a read-only question. Use the mission controls for changes. No action was taken.")
	}
	if len(sections) == 0 || mentions("status progress next now blocked blockers pending finished done") {
		status := fmt.Sprintf("Revision %d is %s.", m.Revision, m.State)
		if m.Result != "" {
			status += " " + excerpt(m.Result, 720)
		}
		if len(sections) == 0 {
			status += " I can look up the plan, team, budget, checks, changes and publication from this mission’s records."
		}
		sections = append([]string{status}, sections...)
	}
	return excerpt(strings.Join(sections, "\n\n"), 6000), refs
}
