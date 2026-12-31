package providers

import (
	"regexp"
	"slices"
	"strings"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
	"github.com/eoisa/isa-harness/internal/strictjson"
)

// A statement is a convenience for copying an exact before value. It is
// computed only from file bytes present in this builder's current prompt.
// The scheduler still checks submitted ranges, grants and the base snapshot.
type statement struct {
	Option   int    `json:"option"`
	Path     string `json:"path"`
	Line     int    `json:"line"`
	Before   string `json:"before"`
	Untested string `json:"untestedAlternative,omitempty"`
}

// Offer a source-only alternative after a verified failure on this
// exact statement. Exclude every prior attempt. Private checks, model
// observations, and file names play no role in generating the suggestion.
func (s statement) alternative(artifacts []core.Artifact) string {
	value := alternateGuard(strings.TrimRight(s.Before, "\r\n"))
	if value == "" || !project.LocalStatement(value) {
		return ""
	}
	candidate := styleFunctionLine(s.Before, value)
	if len(candidate) > 512 {
		return ""
	}
	changed := map[string]bool{}
	for _, a := range artifacts {
		if a.Kind != "patch" || len(a.Edits) != 1 || a.Edits[0].Path != s.Path || a.Edits[0].Before != s.Before {
			continue
		}
		if a.Edits[0].After == candidate {
			return ""
		}
		if a.ID != "" {
			changed[a.ID] = true
		}
	}
	for _, a := range artifacts {
		if a.Kind == "verdict" && !a.Passed && changed[a.Verifies] {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// Offer a concrete change to a condition as a proposal. Derive
// the operands only from the complete source in the very same request.
func (s statement) conditionOption(source string, artifacts []core.Artifact) string {
	return s.scopedCondition(source, artifacts, false)
}

// For separately assigned files, propose a boundary adjustment on a
// direct returned comparison too. Never suggest inverting a standalone
// permission guard on that path. Builders can still write their own edit.
var returnedBoundary = regexp.MustCompile(`^(return[ \t]+(` + ident + `)[ \t]*)(<=|>=|<|>)([ \t]*(` + ident + `|-?[0-9]+)[ \t]*;)$`)

func (s statement) scopedCondition(source string, artifacts []core.Artifact, fileTeam bool) string {
	var args []string
	if head, _, ok := strings.Cut(source, "\n"); ok {
		if sig := params.FindStringSubmatch(strings.TrimSpace(head)); len(sig) > 0 {
			for _, token := range strings.Split(sig[2], ",") {
				args = append(args, strings.TrimSpace(token))
			}
		}
	}
	line := strings.TrimSpace(s.Before)
	option := togglePair(line, args)
	if option == "" && fileTeam {
		if p := returnedBoundary.FindStringSubmatch(line); len(p) > 0 && slices.Contains(args, p[2]) && (slices.Contains(args, p[5]) || p[5][0] == '-' || p[5][0] >= '0' && p[5][0] <= '9') {
			option = p[1] + map[string]string{"<": "<=", "<=": "<", ">": ">=", ">=": ">"}[p[3]] + p[4]
		}
	}
	if option == "" && (!fileTeam || !booleanGuard.MatchString(line)) {
		option = alternateGuard(line)
	}
	if option == "" || !project.LocalStatement(option) {
		return ""
	}
	after := styleFunctionLine(s.Before, option)
	if len(after) > 512 {
		return ""
	}
	for _, a := range artifacts {
		if a.Kind != "patch" {
			continue
		}
		for _, e := range a.Edits {
			if e.Path == s.Path && e.Before == s.Before && e.After == after {
				return ""
			}
		}
	}
	return option
}

func (f *frame) statements(j core.Job) []statement {
	if j.Mission.Mode != core.Connected || j.Mission.SourceReview == "" || j.Task.Role != "builder" || !j.Task.Grant.Read || !j.Task.Grant.Edit {
		return nil
	}
	var history []string
	for _, v := range f.data["history"].([]any) {
		if s, ok := v.(string); ok {
			history = append(history, s)
		}
	}
	sent := fileRanges(j, history, nil)
	byTurn := map[int]int{}
	for _, r := range sent {
		byTurn[r.Turn] = r.Bytes
	}
	var choices []statement
	seen := map[string]map[int]bool{}
	budget := min(f.left/3, 5600)
	for k := len(j.Task.Reads) - 1; k >= 0; k-- {
		r := j.Task.Reads[k]
		n := byTurn[r.Turn]
		source := j.Snapshot.Files[r.Path]
		if n < 1 || r.Kind != "read" || r.Offset < 0 || r.Offset > len(source)-n || n > len(r.Body) || source[r.Offset:r.Offset+n] != r.Body[:n] ||
			!project.Modifiable(r.Path) || len(j.Mission.Editable) > 0 && !slices.Contains(j.Mission.Editable, r.Path) {
			continue
		}
		if seen[r.Path] == nil {
			seen[r.Path] = map[int]bool{}
		}
		end := 0
		for line, value := range strings.SplitAfter(source, "\n") {
			start := end
			end += len(value)
			if end > r.Offset+n {
				break
			}
			if start < r.Offset || seen[r.Path][line] || len(value) > 512 || !project.LocalStatement(value) || strings.Count(source, value) != 1 {
				continue
			}
			option := statement{Option: len(choices) + 1, Path: r.Path, Line: line + 1, Before: value}
			option.Untested = option.alternative(j.Artifacts)
			if (j.Mission.DetachedPair || j.Mission.FileTeam() || j.Task.Failures > 0) && r.Offset == 0 && n == len(source) {
				option.Untested = option.scopedCondition(source, j.Artifacts, j.Mission.FileTeam())
			}
			old := f.left
			if !f.add("statements", option, budget) {
				return choices
			}
			choices = append(choices, option)
			seen[r.Path][line] = true
			budget -= old - f.left
			if len(choices) == 32 {
				return choices
			}
		}
	}
	return choices
}

// Decode against the exact menu retained for this one call. Neither a
// provider nor forum content can supply the path or the original bytes.
func replaceStatement(text string, choices []statement) (core.Action, bool) {
	if len(choices) == 0 {
		return core.Action{}, false
	}
	var tried struct {
		Kind   string `json:"kind"`
		Option int    `json:"option"`
		Text   string `json:"text"`
	}
	if strictjson.Decode(strings.NewReader(text), &tried, 128<<10) == nil && tried.Kind == "try" && tried.Option > 0 && tried.Option <= len(choices) && strings.TrimSpace(tried.Text) != "" {
		choice := choices[tried.Option-1]
		if choice.Option != tried.Option || choice.Untested == "" {
			return core.Action{}, false
		}
		edit := project.Edit{Path: choice.Path, Before: choice.Before, After: styleFunctionLine(choice.Before, choice.Untested)}
		return core.Action{Kind: "patch", Text: tried.Text, Edits: []project.Edit{edit}}, true
	}
	var r struct {
		Kind        string  `json:"kind"`
		Option      int     `json:"option"`
		Replacement *string `json:"replacement"`
		Text        string  `json:"text"`
	}
	if strictjson.Decode(strings.NewReader(text), &r, 128<<10) != nil || r.Kind != "replace" || r.Option < 1 || r.Option > len(choices) || r.Replacement == nil ||
		strings.TrimSpace(r.Text) == "" || len(*r.Replacement) > 512 {
		return core.Action{}, false
	}
	// Accept a single unchanged line of trailing context only if it was
	// also in this prompt, immediately adjacent in the same file. This
	// never grants a second edit or a way to supply a new source line.
	choice := choices[r.Option-1]
	replacement := *r.Replacement
	if first, suffix, found := strings.Cut(replacement, "\n"); found {
		if suffix != "" {
			visible := false
			for _, next := range choices {
				if next.Path == choice.Path && next.Line == choice.Line+1 && suffix == next.Before {
					visible = true
					break
				}
			}
			if !visible {
				return core.Action{}, false
			}
		}
		replacement = strings.TrimSuffix(first, "\r")
	}
	if strings.ContainsAny(replacement, "\r\n\u2028\u2029") {
		return core.Action{}, false
	}
	if choice.Option != r.Option || strings.TrimSpace(replacement) == "" && *r.Replacement != "" {
		return core.Action{}, false
	}
	edit := project.Edit{Path: choice.Path, Before: choice.Before, After: styleFunctionLine(choice.Before, replacement)}
	if edit.Before == edit.After || len(edit.After) > 512 || edit.After != "" && !project.LocalStatement(edit.After) {
		return core.Action{}, false
	}
	return core.Action{Kind: "patch", Text: r.Text, Edits: []project.Edit{edit}}, true
}

// Avoid spending every retry on the same improvement as a sibling builder.
// Only focus the menu when there is a measured improvement, an untried
// condition in this request, and the two-edit policy permits combination.
// These are proposals only. The scheduler still checks reads and patch scope.
func (f *frame) untriedConditions(j core.Job, choices []statement) []statement {
	pair, ok := j.Mission.PairProfile()
	if !ok || !j.Mission.DetachedPair || len(choices) < 2 || j.Task.Role != "builder" || !j.Task.Grant.Edit {
		return choices
	}
	graded := map[string]core.Artifact{}
	for _, a := range j.Artifacts {
		if a.Mission != j.Mission.ID || a.Revision != j.Mission.Revision || a.Kind != "verdict" {
			continue
		}
		if a.Passed {
			return choices
		}
		if s := a.Scores; s != nil && s.Total >= 2 && s.Total <= 96 && s.Valid(false) && s.Candidate > s.Baseline {
			graded[a.Verifies] = a
		}
	}
	if len(graded) == 0 {
		return choices
	}
	seen := map[string]bool{}
	improved := false
	for _, a := range j.Artifacts {
		if a.Mission != j.Mission.ID || a.Revision != j.Mission.Revision || a.Kind != "patch" || len(a.Edits) != 1 || a.Edits[0].Path != pair.Path || len(a.Parts) != 0 {
			continue
		}
		seen[a.Edits[0].Before] = true
		if v, ok := graded[a.ID]; ok && a.Base == j.Snapshot.Hash() && v.Base == a.Base && a.Hash != "" && v.Hash == a.Hash {
			improved = true
		}
	}
	if !improved {
		return choices
	}
	var fresh []statement
	for _, s := range choices {
		line := strings.TrimSpace(s.Before)
		if seen[s.Before] || s.Path != pair.Path || !(strings.HasPrefix(line, "if (") || strings.HasPrefix(line, "if(")) {
			continue
		}
		s.Option = len(fresh) + 1
		fresh = append(fresh, s)
	}
	if len(fresh) == 0 || len(fresh) == len(choices) {
		return choices
	}
	var menu []any
	for _, s := range fresh {
		menu = append(menu, s)
	}
	f.data["statements"] = menu
	return fresh
}
