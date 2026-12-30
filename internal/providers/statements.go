package providers

import (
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
