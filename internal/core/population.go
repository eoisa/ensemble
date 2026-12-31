package core

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/eoisa/isa-harness/internal/project"
)

// Recognize a short, affirmative instruction from the current owner goal.
// Never search the model's paraphrase, a card title, a board post or a CSV.
// The optional question before it must not limit the sample or quote text.
var populationSentence = regexp.MustCompile(`^(?:([^.!?\n\r]{1,320})\?[ \t\n]+)?([^.!?\n\r]{1,160})[.!]?$`)
var populationConflict = regexp.MustCompile(`(?i)\b(no|not|never|avoid|except|unless|but|without|only|just|if|either|exclude|excluding|filter|filtered|subset|recent|latest|last|instead|ignore|versus|vs|omit|skip|current|prior|first|where|before|after|previous|limited|limit|restrict|restricted|disregard|quote|phrase|sentence|wording|say|example|instruction)\b`)
var populationEquality = regexp.MustCompile(`^(?i:use only rows where) ([A-Za-z0-9_]+) = ([\p{L}\p{N}_][\p{L}\p{N}_/-]*)$`)

func requestedPopulation(goal string) (*project.Filter, bool) {
	parts := populationSentence.FindStringSubmatch(strings.TrimSpace(goal))
	if len(parts) != 3 || strings.ContainsAny(parts[1], "\"'\x60“”‘’<>:;=\\/()[]{}") || populationConflict.MatchString(parts[1]) {
		return nil, false
	}
	switch strings.ToLower(parts[2]) {
	case "use all rows", "include all rows", "include everyone in the sample":
		return nil, true
	}
	if m := populationEquality.FindStringSubmatch(parts[2]); len(m) == 3 {
		// Labels in the source are case-sensitive.
		return &project.Filter{Column: m[1], Equals: m[2]}, true
	}
	return nil, false
}

// Limit selection only when the choices describe one rate over the same
// source bytes, and exactly one of them matches the owner's instruction.
// Keep the original numbered key so a restricted request cannot renumber it.
func matchPopulation(goal string, options []ProposedCheck, artifacts []Artifact) []ProposedCheck {
	if len(options) < 2 {
		return options
	}
	filter, ok := requestedPopulation(goal)
	if !ok {
		return options
	}
	var base, selected *project.Baseline
	var choice ProposedCheck
	for _, option := range options {
		if !strings.HasPrefix(option.Key, "rate_") {
			return options
		}
		var b *project.Baseline
		for _, a := range artifacts {
			if a.ID == option.Basis {
				b = a.Baseline
				break
			}
		}
		if b == nil || b.Digest == "" || b.Selected < 1 || b.Rows < b.Selected {
			return options
		}
		if base == nil {
			base = b
		}
		if base.Digest != b.Digest || base.Group != b.Group || base.Successes != b.Successes || base.Trials != b.Trials || base.Rows != b.Rows {
			return options
		}
		if (filter == nil && b.Filter == nil && b.Selected == b.Rows) || (filter != nil && b.Filter != nil && *filter == *b.Filter) {
			if selected != nil {
				return options
			}
			selected = b
			choice = option
		}
	}
	if selected == nil {
		return options
	}
	choice.PopulationFixed = true
	wording := "all rows"
	if filter != nil {
		wording = filter.Column + " = " + filter.Equals
	}
	choice.Population = fmt.Sprintf("Your request specified %s (%d of %d supplied rows). %s", wording, selected.Selected, selected.Rows, choice.Population)
	return []ProposedCheck{choice}
}
