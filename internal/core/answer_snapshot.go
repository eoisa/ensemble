package core

import (
	"fmt"
	"strings"
	"time"
	"unicode"
)

type questionWords map[string]bool

func terms(text string) questionWords {
	result := questionWords{}
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		result[w] = true
	}
	return result
}
func (q questionWords) mentions(keys string) bool {
	for _, w := range strings.Fields(keys) {
		if q[w] {
			return true
		}
	}
	return false
}
func (q questionWords) activity() bool {
	return q.mentions("simultaneous simultaneously overlap concurrency concurrent concurrently utilization occupancy activity intervals") ||
		q.mentions("window target parallel peak active minimum average") && q.mentions("measurement meet met time workers agents many model tools runs window tasks slots processes")
}
func (q questionWords) capacity() bool {
	return q.mentions("capacity forecast forecasts bottleneck bottlenecks quota quotas throttle throttled throttling") ||
		q.mentions("fit afford") && q.mentions("workers jobs tasks slots budget")
}

// This value is never decoded from an HTTP body and never leaves the server.
// A second authorization in the write transaction fences a change of view.
type questionSnapshot struct {
	scope                  Scope
	actor, id, text, state string
	generation, revision   int
	at                     time.Time
	lines                  []string
}

func (q Question) NeedsSnapshot() bool {
	words := terms(q.Text)
	return words.activity() || words.capacity() || words.builderReview()
}

// PrepareQuestion performs potentially large interval sweeps and queue
// forecasts in a read-only snapshot, outside the workspace writer. The
// idempotency key and the rate limit are checked before expensive reads.
func (t *Tx) PrepareQuestion(key, id string, q *Question) error {
	q.snapshot = nil
	if !ValidID(key) {
		return ErrInvalid
	}
	var found bool
	if t.read("SELECT true FROM ensemble.receipts WHERE actor=$1 AND key=$2", &found, t.Actor.ID, key) {
		return t.failure
	}
	m, err := t.checkQuestion(id, *q)
	if err != nil {
		return err
	}
	stamp := questionSnapshot{scope: t.Scope, actor: t.Actor.ID, id: id, text: strings.TrimSpace(q.Text), state: m.State, generation: m.Generation, revision: m.Revision, at: t.Now}
	words := terms(stamp.text)
	if words.builderReview() {
		stamp.lines = append(stamp.lines, t.explainBuilderHistory(m))
	}
	if words.activity() {
		stamp.lines = append(stamp.lines, t.explainActivity(m, words))
	}
	if words.capacity() {
		f, err := t.Forecast(m)
		if err != nil {
			return err
		}
		stamp.lines = append(stamp.lines, forecastAnswer(f, m))
	}
	q.snapshot = &stamp
	return t.failure
}
func (t *Tx) snapshotAnswer(m Mission, text string, s *questionSnapshot) string {
	if s == nil || s.scope != t.Scope || s.actor != t.Actor.ID || s.id != m.ID || s.text != text || s.revision != m.Revision ||
		s.generation != m.Generation || s.state != m.State || s.at.After(t.Now) || t.Now.Sub(s.at) > 30*time.Second || len(s.lines) == 0 {
		return "I don’t have a current measurement for this request. Check Activity or refresh the capacity forecast."
	}
	return "As of " + s.at.UTC().Format("15:04:05 UTC") + "\n" + strings.Join(s.lines, "\n\n")
}

func (t *Tx) explainActivity(m Mission, q questionWords) string {
	planned := m.Measurement != nil && !q.mentions("elapsed entire whole lifetime")
	a, err := t.measureActivity(m, planned, false)
	if err != nil {
		if planned {
			return "The original measurement window is unavailable for this revision or generation. I can check the elapsed run separately."
		}
		return "Activity is unavailable for this revision."
	}
	s := a.Summary
	window := "Elapsed run"
	if planned {
		window = "Declared window"
	}
	prefix := ""
	if m.Measurement == nil && q.mentions("planned window target") {
		prefix = "No window was declared before this run. "
	}
	facts := fmt.Sprintf("%s%s · %s.", prefix, window, time.Duration(s.Window.DurationNS))
	switch {
	case s.Peak == 0:
		// Lack of qualified observations cannot tell us whether workers were idle.
	case s.Peak == 1 && s.Minimum == 1:
		facts += " One worker was active throughout."
	case s.Minimum == s.Peak:
		facts += fmt.Sprintf(" The observed count stayed at %d simultaneous workers.", s.Peak)
	default:
		facts += fmt.Sprintf(" Observed simultaneous workers ranged from %d to %d, averaging %.2f.", s.Minimum, s.Peak, s.Average)
	}
	switch {
	case s.ModelMean > 0 && s.ToolMean > 0:
		facts += fmt.Sprintf(" On average, %.2f workers were using models and %.2f were running tools.", s.ModelMean, s.ToolMean)
	case s.ToolMean > 0:
		facts += " All measured work was tool activity."
	case s.ModelMean > 0:
		facts += " All measured work was model activity."
	}
	if planned {
		switch a.Phase {
		case "scheduled":
			facts = fmt.Sprintf("The %s window for %d simultaneous workers has not started yet.", time.Duration(s.Window.DurationNS), s.Window.Target)
		case "counting", "settling":
			facts += fmt.Sprintf(" The target is %d. This is provisional. The full window is in the denominator, and outstanding work has no credit yet.", s.Window.Target)
		case "early_finish":
			facts += fmt.Sprintf(" The mission ended before the window closed. It fell below %d workers for %s in the declared window.", s.Window.Target, time.Duration(s.BelowNS))
		case "incomplete":
			facts += " This run did not reach delivery. The measurement is incomplete."
		case "complete":
			if s.MeetsOverlap {
				facts += fmt.Sprintf(" The observed count met the target of %d throughout the window.", s.Window.Target)
			} else {
				facts += fmt.Sprintf(" The count fell below the target of %d for %s.", s.Window.Target, time.Duration(s.BelowNS))
			}
		}
	} else if !m.Terminal() {
		facts += " This is provisional. Outstanding work has no credit yet."
	}
	if a.Phase != "scheduled" && s.Peak == 0 {
		facts += " No intervals qualified. This does not establish that workers were idle."
	}
	return facts + " Only accepted model output and checker progress with reliable timing count. Queues and leases alone earn no credit."
}

func forecastAnswer(f Forecast, m Mission) string {
	if m.Terminal() {
		return "This mission is closed. No more work can start."
	}
	text := fmt.Sprintf("Capacity · %d slots available across the applicable limits, %d assignments ready. %d of %d examined assignments fit the current limits.", f.Free, f.Ready, f.Fits, f.Considered)
	if m.Mode == Connected {
		text += fmt.Sprintf(" Up to %s in new reservations for that group, with %s available across the mission and workspace.", moneyText(f.Reserve), moneyText(f.Available))
	}
	if f.RateLimited > 0 {
		text += fmt.Sprintf(" Rate or turn limits affect %d.", f.RateLimited)
	}
	if f.RetryLimited > 0 {
		text += fmt.Sprintf(" The matrix retry allowance blocks %d.", f.RetryLimited)
	}
	if f.BudgetLimited > 0 {
		text += fmt.Sprintf(" Budget limits affect %d.", f.BudgetLimited)
	}
	if f.Unpriced > 0 {
		text += fmt.Sprintf(" Pricing is incomplete for %d.", f.Unpriced)
	}
	if f.State != "running" {
		text += " Admission is inactive while this mission is " + f.State + "."
	}
	return text + " This estimate grants no additional slots or spend."
}
