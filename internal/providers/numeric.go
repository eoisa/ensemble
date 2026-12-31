package providers

import (
	"regexp"
	"slices"
	"strings"

	"github.com/eoisa/isa-harness/internal/core"
)

// Allow a second builder to revisit a line with an independently checked
// attempt, even before a duplicate submission uses up a retry. The scores
// authorize a search for alternatives. They never supply new source text.
func checkedLines(j core.Job) (map[string]bool, bool) {
	m := j.Mission
	if m.Mode != core.Local || m.LocalModel != core.DeviceModel || m.Deliverable != "change" ||
		m.Publish || m.Checks == nil || j.Checks != nil || j.Task.Role != "builder" ||
		!j.Task.Grant.Read || !j.Task.Grant.Edit || j.Task.Grant.Target != "" && j.Task.Grant.Target != m.Checks.Path {
		return nil, false
	}
	path := m.Checks.Path
	code := j.Snapshot.Files[path]
	if code == "" || len(code) > 3200 || !slices.ContainsFunc(j.Task.History, func(line string) bool {
		file, body, ok := observedFile(j.Task, line)
		return ok && file == path && body == code
	}) {
		return nil, false
	}
	var base string
	patches := map[string]core.Artifact{}
	for _, a := range j.Artifacts {
		if a.Kind != "patch" || a.ID == "" || a.Mission != m.ID || a.Revision != m.Revision || a.Author == "" ||
			len(a.Edits) != 1 || a.Edits[0].Path != path || a.Hash == "" || a.Base == "" {
			continue
		}
		if base == "" {
			base = j.Snapshot.Hash()
		}
		if a.Base == base {
			patches[a.ID] = a
		}
	}
	lines := map[string]bool{}
	displaced := false
	for _, v := range j.Artifacts {
		p, ok := patches[v.Verifies]
		if ok && v.Kind == "verdict" && !v.Passed && v.Mission == m.ID && v.Revision == m.Revision &&
			v.Author != "" && v.Author != p.Author && v.Base == p.Base && v.Hash == p.Hash &&
			(v.Scores != nil && v.Scores.Valid(false) && v.Scores.Total == m.Checks.Count || v.Scores == nil && m.PairStatements()) {
			// A paired syntax failure may prompt an alternative, but
			// supplies no score for ordering or combining components.
			displaced = displaced || removedHelper(j, p.Edits[0])
			before := p.Edits[0].Before
			lines[before] = lines[before] || v.Scores != nil
		}
	}
	return lines, displaced
}

var (
	// Only arithmetic on named arguments. Never copy a subexpression
	// from a comment, property access, second statement or unknown call.
	roundDivision   = regexp.MustCompile(`^(return[ \t]+Math\.)(ceil|floor|round)(\([ \t]*(` + ident + `)[ \t]*/[ \t]*(` + ident + `)[ \t]*\);)$`)
	unitOffset      = regexp.MustCompile(`^(return[ \t]+(Math\.(?:min|max)\([ \t]*-?[0-9]{1,6}[ \t]*,[ \t]*)?(` + ident + `)(?:[ \t]*[-+][ \t]*(` + ident + `))?)[ \t]*[-+][ \t]*1[ \t]*(\)?);$`)
	threeTerms      = regexp.MustCompile(`^(return[ \t]+Math\.(?:min|max)\([ \t]*-?[0-9]{1,6}[ \t]*,[ \t]*)(` + ident + `)[ \t]*([-+])[ \t]*(` + ident + `)[ \t]*([-+])[ \t]*(` + ident + `)\);$`)
	scaledThreshold = regexp.MustCompile(`^(return[ \t]+(` + ident + `)[ \t]*\*[ \t]*[1-9][0-9]{0,5}[ \t]*)(<=|>=|<|>)([ \t]*(` + ident + `)[ \t]*\*[ \t]*[1-9][0-9]{0,5};)$`)
)

// numericChoices keeps the visible operands intact. A choice is just
// another proposal and must pass the original execution and review gates.
func numericChoices(line string, args []string) []string {
	if p := roundDivision.FindStringSubmatch(line); len(p) > 0 && slices.Contains(args, p[4]) && slices.Contains(args, p[5]) {
		var choices []string
		for _, fn := range []string{"ceil", "floor", "round"} {
			if fn != p[2] {
				choices = append(choices, p[1]+fn+p[3])
			}
		}
		return choices
	}
	if p := unitOffset.FindStringSubmatch(line); len(p) > 0 && (p[2] == "") == (p[5] == "") && slices.Contains(args, p[3]) && (p[4] == "" || slices.Contains(args, p[4])) {
		return []string{p[1] + p[5] + ";"}
	}
	if p := threeTerms.FindStringSubmatch(line); len(p) > 0 && slices.Contains(args, p[2]) && slices.Contains(args, p[4]) && slices.Contains(args, p[6]) {
		flip := func(sign string) string {
			if sign == "+" {
				return "-"
			}
			return "+"
		}
		expr := func(first, last string) string {
			return p[1] + p[2] + " " + first + " " + p[4] + " " + last + " " + p[6] + ");"
		}
		return []string{expr(p[3], flip(p[5])), expr(flip(p[3]), p[5])}
	}
	if p := scaledThreshold.FindStringSubmatch(line); len(p) > 0 && slices.Contains(args, p[2]) && slices.Contains(args, p[5]) {
		return []string{p[1] + toggleBoundary(p[3]) + p[4]}
	}
	return nil
}

func toggleBoundary(op string) string {
	if len(op) == 1 {
		return op + "="
	}
	return op[:1]
}

// Ignore formatting differences between tried arithmetic statements.
// This comparison is never used to rewrite a string or generate code.
func compactArithmetic(s string) string {
	return strings.Join(strings.Fields(s), "")
}
