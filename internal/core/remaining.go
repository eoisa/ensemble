package core

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// Recognize questions about remaining work separately from remaining
// money, credentials, approvals and available slots.
func (q questionWords) remaining() bool {
	// A time word can belong to another subject. Keep a combined
	// question about time to finish and cost eligible for both answers.
	if q.mentions("credentials access permissions permission approvals approval slots licenses bill billed cost costs money spend spending budget dollars balance quota limits") &&
		!q.mentions("eta finish finished deliver delivered done ready complete completed progress work tasks cases jobs assignments") {
		return false
	}
	if q.mentions("eta") || q.mentions("estimate estimated estimates") && q.mentions("time work effort finish completion done") ||
		q.mentions("when") && q.mentions("finish finished done deliver delivered ready complete completed") ||
		q.mentions("what") && q.mentions("time") && q.mentions("will") && q.mentions("finish finished done ready complete completed") ||
		q.mentions("how") && (q.mentions("longer far close") || q.mentions("going") && !q.mentions("to")) ||
		q.mentions("where") && q.mentions("we you") && q.mentions("at stand standing are") ||
		q.mentions("progress") && q.mentions("update overall mission") {
		return true
	}
	if q.mentions("left remaining remains remain outstanding more still") && q.mentions("work effort tasks assignments jobs cases time hours minutes days do done finish complete unfinished") {
		return true
	}
	if q.mentions("how") && q.mentions("long") && q.mentions("will until take time finish much") && !q.mentions("cost price budget money") {
		return true
	}
	return q.mentions("left remains") && q.mentions("what anything") && !q.mentions("workers agents decisions")
}

func commaCount(n int) string {
	text := fmt.Sprint(n)
	for i := len(text) - 3; i > 0; i -= 3 {
		text = text[:i] + "," + text[i:]
	}
	return text
}

func unitsLeft(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return commaCount(n) + " " + noun
}

// Use the same authorized reading already saved with this answer. Assignment
// totals can grow when a coordinator delegates or a verifier asks for a repair.
func remainingWork(m Mission, before recordedAnswer, r reading, at time.Time) string {
	var rows []string
	add := func(format string, args ...any) { rows = append(rows, fmt.Sprintf(format, args...)) }
	stopped := m.State == "blocked" || m.State == "paused"
	if !stopped {
		add("Revision %d is %s.", m.Revision, m.State)
	}
	if m.Terminal() {
		if m.State == "delivered" {
			if m.Mode == Evaluation && m.Corpus != nil {
				add("The evaluation finished. %s of %s passed.", commaCount(r.Grades.Passed), unitsLeft(r.Grades.Cases, "example"))
			} else {
				add("The requested delivery is complete.")
			}
		} else if m.State == "archived" {
			add("No new assignments are scheduled for this archived run.")
		} else {
			add("This run ended without a completed delivery.")
		}
		if m.Held > 0 {
			add("There is still %s reserved. Check the ledger.", moneyText(m.Held))
		}
	} else if m.State == "publishing" {
		add("Publication is still open. The next update depends on the delivery receipts.")
	} else if m.Mode == Evaluation && m.Corpus != nil && !m.ChoosingEvaluation() {
		jobs, cases := m.Corpus.Jobs, m.Corpus.Cases
		add("%s of %s graded.", commaCount(r.Grades.Jobs), unitsLeft(jobs, "job"))
		if jobs > r.Grades.Jobs {
			add("Still awaiting grades for %s across %s.", unitsLeft(cases-r.Grades.Cases, "example"), unitsLeft(jobs-r.Grades.Jobs, "job"))
		}
		if r.Provisional > 0 {
			add("That includes %s from unfinished jobs. A retry can reduce that count.", unitsLeft(r.Provisional, "provisional example"))
		}
		if !stopped && r.Grades.Jobs == jobs {
			add("The lead still needs to finish the report.")
		}
		if !stopped && r.Grades.Jobs < jobs {
			add("%s", checkTime(m, before, r, at))
		}
	} else if !m.WaitForOwner {
		c := r.Counts
		add("%s of %s accepted. %s still open, including %s ready and %s leased.", commaCount(c.Accepted), unitsLeft(c.Total, "current assignment"), commaCount(max(0, c.Total-c.Accepted)), commaCount(c.Ready), commaCount(c.Leased))
		if !stopped {
			switch {
			case m.ChoosingEvaluation():
				add("The lead must first select an authorized check.")
			case m.Repairing:
				add("A correction still needs an independent check.")
			case m.Deliverable == "report":
				add("The lead still owes a final report.")
			case m.Deliverable == "change":
				add("The lead still needs to deliver an independently verified change.")
			}
			if m.Publish && r.Delivery == "" {
				add("GitHub publication still needs confirmation.")
			}
			add("Delegation and retries can add work. These counts cannot predict a finish time.")
		}
	}
	if !m.Terminal() && !stopped && !m.Expires.IsZero() {
		if at.Before(m.Expires) {
			add("The mission limit is %s. Work may stop earlier.", m.Expires.UTC().Format("2 Jan 2006 at 15:04 UTC"))
		} else {
			add("The mission time limit has passed.")
		}
	}
	return strings.Join(rows, " ")
}

// Carry only the time and total of the earliest compatible observation,
// never the earlier question, answer, private posts or a message chain.
type paceReading struct {
	At    time.Time `json:"at"`
	Cases int       `json:"cases"`
}

func usableRate(m Mission, r reading, at time.Time) bool {
	return m.State == "running" && m.Mode == Evaluation && m.Corpus != nil && m.Corpus.Matrix != "" &&
		m.Corpus.ValidSize() && m.MatrixRetries == 0 && (m.Expires.IsZero() || at.Before(m.Expires)) &&
		r.Generation == m.Generation && r.State == "running" && r.Slots == m.Slots && r.Retries == 0 &&
		r.Provisional > 0 && r.Provisional < m.Corpus.Cases && r.Grades.Cases >= 0 &&
		r.Grades.Cases < m.Corpus.Cases-r.Provisional && !r.LastPage.IsZero() &&
		!at.Before(r.LastPage) && at.Sub(r.LastPage) <= Lease
}

func comparableRate(m Mission, prior recordedAnswer, at time.Time) bool {
	return prior.ID != "" && prior.Mission == m.ID && prior.Revision == m.Revision && at.After(prior.At) &&
		at.Sub(prior.At) <= time.Hour && usableRate(m, prior.Checkpoint, prior.At)
}

func (r reading) reported() int { return r.Provisional + r.Grades.Cases }

func (r reading) advanced(old reading) bool {
	return r.Grades.Cases >= old.Grades.Cases && r.Grades.Jobs >= old.Grades.Jobs && r.reported() > old.reported()
}

func firstReport(m Mission, prior recordedAnswer, r reading, at time.Time) *paceReading {
	if !usableRate(m, r, at) {
		return nil
	}
	fresh := &paceReading{at, r.reported()}
	if !comparableRate(m, prior, at) {
		return fresh
	}
	old := prior.Checkpoint
	// Reopening the same page seconds later should not reset a trend.
	if !r.advanced(old) && !(at.Sub(prior.At) < 2*time.Minute && r.Provisional == old.Provisional && r.Grades == old.Grades) {
		return fresh
	}
	if first := old.FirstReport; first != nil && !first.At.After(prior.At) && at.Sub(first.At) <= time.Hour &&
		first.Cases > 0 && first.Cases <= old.reported() {
		return first
	}
	return &paceReading{prior.At, old.reported()}
}

func checkTime(m Mission, prior recordedAnswer, current reading, at time.Time) string {
	const unknown = "There is no reliable finish time from these counts."
	const needed = "A pace estimate needs two recent check-ins at least two minutes apart with the same worker limit."
	if !usableRate(m, current, at) {
		return unknown
	}
	if !comparableRate(m, prior, at) {
		return needed
	}
	if !current.advanced(prior.Checkpoint) {
		return unknown
	}
	last := paceReading{prior.At, prior.Checkpoint.reported()}
	from := last
	if first := current.FirstReport; first != nil && first.At.Before(last.At) && at.Sub(first.At) <= time.Hour &&
		first.Cases > 0 && first.Cases <= last.Cases {
		from = *first
	}
	elapsed := at.Sub(from.At)
	if elapsed < 2*time.Minute {
		return needed
	}
	// The largest permitted matrix can exceed 100 billion cases. Multiplying
	// by a duration in nanoseconds would overflow an int64.
	estimate := func(start paceReading) float64 {
		return float64(m.Corpus.Cases-current.reported()) * at.Sub(start.At).Seconds() / float64(current.reported()-start.Cases)
	}
	seconds := estimate(from)
	exceeds := func(s float64) bool { return !m.Expires.IsZero() && s >= m.Expires.Sub(at).Seconds() }
	if exceeds(seconds) {
		return "At the measured rate, checking alone would reach the mission time limit. This estimate includes provisional work."
	}
	if seconds > 24*60*60 {
		return unknown
	}
	// Once there are fewer jobs than slots, the final job determines the
	// finish. Avoid a countdown shorter than the minimum sampling span
	// after more jobs have finished, even when a user pins one interval.
	tail := m.Corpus.Jobs-current.Grades.Jobs < m.Slots && current.Grades.Jobs > prior.Checkpoint.Grades.Jobs
	if tail && seconds < 120 {
		if at.Sub(last.At) >= 2*time.Minute && exceeds(estimate(last)) {
			return "At the latest rate, checking alone would reach the mission time limit. This estimate includes provisional work."
		}
		return fmt.Sprintf("The ungraded job count fell from %s to %s since the prior reading. The recorded count rose by %s in %d seconds, including provisional work. Fewer jobs can run together now. The last jobs can take longer than the average suggests, so there is no reliable finish time.", commaCount(m.Corpus.Jobs-prior.Checkpoint.Grades.Jobs), commaCount(m.Corpus.Jobs-current.Grades.Jobs), commaCount(current.reported()-from.Cases), int(elapsed.Seconds()))
	}
	details := ""
	if from.At.Before(last.At) && at.Sub(last.At) >= 2*time.Minute {
		recent := estimate(last)
		if exceeds(recent) {
			details = " The latest interval alone would take checking beyond the mission time limit."
		} else if math.Abs(recent-seconds) >= 60 && math.Max(recent, seconds) >= 1.2*math.Min(recent, seconds) {
			details = fmt.Sprintf(" The latest %d seconds alone suggest %s more.", int(at.Sub(last.At).Seconds()), checkSpan(recent))
		}
	}
	return fmt.Sprintf("The recorded count rose by %s in %d seconds, including provisional work. At that rate, checking would take %s more.%s Slow jobs and final review can change the finish time.", commaCount(current.reported()-from.Cases), int(elapsed.Seconds()), checkSpan(seconds), details)
}

func checkSpan(seconds float64) string {
	if seconds < 60 {
		return "less than a minute"
	}
	if seconds == 60 {
		return "about a minute"
	}
	if seconds > 24*60*60 {
		return "over a day"
	}
	return fmt.Sprintf("about %d minutes", int(math.Ceil(seconds/60)))
}
