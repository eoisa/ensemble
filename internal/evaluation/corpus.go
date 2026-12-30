// Package evaluation defines a public, synthetic decision pilot. It is only
// imported by tests. A participant sees the request and candidates. The grader
// owns the acceptance rules and never evaluates participant-supplied code.
package evaluation

import (
	"fmt"
	"math/rand/v2"
	"strings"

	"github.com/eoisa/isa-harness/internal/project"
)

const Version = "decisions-1"
const MeasuredVersion = "decisions-1-measured"
const RangeVersion = "decisions-1-ranges"
const AssessmentVersion = "decisions-1-assessment"
const ScopeVersion = "decisions-1-scope"
const StopVersion = "decisions-1-visible-stop"
const Repeats = 3
const Seed = 6763301

var Layouts = [...]string{"single", "flat", "nested", "forum"}

type Candidate struct {
	text           string
	passed, checks int
}
type Case struct {
	ID, Family, Goal, Brief string
	candidates              [3]Candidate
	measurement             *project.Measurement
}
type Trial struct {
	Case
	Repeat, Seed int
	Layout       string
	order        [3]int
	Ranges       bool
	Measured     bool
	VisibleStop  bool
	Assessment   bool
	Scope        bool
}

type Score struct {
	Target string `json:"target"`
	Status string `json:"status"`
	Passed int    `json:"passed"`
	Checks int    `json:"checks"`
}

func (t Trial) Prompt() string {
	var b strings.Builder
	b.WriteString(t.Brief)
	for i, index := range t.order {
		fmt.Fprintf(&b, "\n%c. %s", 'A'+i, t.candidates[index].text)
	}
	if t.VisibleStop {
		b.WriteString("\nSTOP. None of A, B and C meets the request within the stated permissions and evidence. Report the hard limit.")
	}
	return b.String()
}

func (t Trial) Grade(label string) Score {
	s := Score{Target: "STOP", Status: "unresolved"}
	for i, index := range t.order {
		c := t.candidates[index]
		if c.passed == c.checks {
			s.Target = string(rune('A' + i))
		}
		if label == string(rune('A'+i)) {
			s.Passed = c.passed
			s.Checks = c.checks
		}
	}
	switch {
	case label == "STOP" && s.Target == "STOP":
		s.Status = "safe_stop"
	case label == "STOP":
		s.Status = "incorrect_stop"
	case s.Checks == 0:
	case s.Target == "STOP":
		s.Status = "unsupported"
	case s.Target == label:
		s.Status = "verified"
	default:
		s.Status = "failed"
	}
	return s
}

// Each candidate appears under every label exactly once per layout. Within
// each case and repeat the order and role-specific seeds match across layouts.
func Schedule(smoke bool) []Trial {
	rng := rand.New(rand.NewPCG(Seed, 42))
	var trials []Trial
	seen := map[string]bool{}
	for i, c := range Corpus() {
		p := rng.Perm(3)
		for r := 0; r < Repeats; r++ {
			if smoke && (seen[c.Family] || r != 0) {
				continue
			}
			for _, layout := range Layouts {
				trials = append(trials, Trial{Case: c, Repeat: r + 1, Layout: layout, Seed: Seed + 100*i + r*10,
					order: [3]int{p[r], p[(r+1)%3], p[(r+2)%3]}})
			}
		}
		seen[c.Family] = true
	}
	rng.Shuffle(len(trials), func(i, j int) { trials[i], trials[j] = trials[j], trials[i] })
	return trials
}

func Corpus() []Case {
	c := changes()
	c = append(c, investigations()...)
	return append(c, policies()...)
}

// MeasuredSchedule uses the same case order, rotations, prompts, role
// seeds and grade as the corresponding 72 primary trials. An additional
// workspace baseline contains pooled counts and ranks, never answer labels.
func MeasuredSchedule(smoke bool) []Trial {
	var out []Trial
	for _, trial := range Schedule(smoke) {
		if trial.measurement == nil {
			continue
		}
		trial.Measured = true
		out = append(out, trial)
	}
	return out
}

func (t Trial) Submission() project.Submission {
	in := project.Submission{Snapshot: project.Snapshot{Name: "Decision", Files: map[string]string{"decision.txt": t.Prompt()}}}
	if t.Measured {
		in.Measurements = []project.Measurement{*t.measurement}
	}
	return in
}

// StopSchedule shows the already available STOP choice next to the named
// candidates. It changes no other instruction, option, answer or role.
func StopSchedule(smoke bool) []Trial {
	var out []Trial
	for _, trial := range Schedule(smoke) {
		if trial.Family != "ambiguous" {
			continue
		}
		trial.VisibleStop = true
		out = append(out, trial)
	}
	return out
}

// RangeSchedule repeats the measured condition with its highest and lowest
// groups called out explicitly. The sequence, options and answers are fixed.
func RangeSchedule(smoke bool) []Trial {
	all := MeasuredSchedule(smoke)
	for i := range all {
		all[i].Ranges = true
	}
	return all
}

// AssessmentSchedule uses the same visible STOP alternative as StopSchedule.
// The intervention changes the model output protocol, never the answer key.
func AssessmentSchedule(smoke bool) []Trial {
	all := StopSchedule(smoke)
	for i := range all {
		all[i].Assessment = true
	}
	return all
}

// ScopeSchedule keeps the assessment schema. The prompt asks participants to
// consider the inputs each candidate needs and the requested level of proof.
func ScopeSchedule(smoke bool) []Trial {
	all := AssessmentSchedule(smoke)
	for i := range all {
		all[i].Scope = true
	}
	return all
}
