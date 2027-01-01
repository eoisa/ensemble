package providers

import (
	"regexp"
	"slices"
	"strings"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/project"
)

// A narrow repair tool for a boolean guard or numeric boundary. It receives only the
// approved source and public patch verdicts. Do not modify a string literal,
// a compound guard or a different line in response to a failed proposal.
var boundary = regexp.MustCompile(`^([ \t]*if[ \t]*\([ \t]*[a-zA-Z_$][a-zA-Z_0-9$]*[ \t]*)(<=|>=|<|>)([ \t]*(?:[a-zA-Z_$][a-zA-Z_0-9$]*|-?[0-9]+)[ \t]*\)[ \t]+return[ \t]+[^;]+;[ \t]*)$`)

var booleanGuard = regexp.MustCompile(`^([ \t]*if[ \t]*\([ \t]*)(!?)([a-zA-Z_$][a-zA-Z_0-9$]*[ \t]*\)[ \t]+return[ \t]+[^;]+;[ \t]*)$`)

func alternateGuard(s string) string {
	if p := boundary.FindStringSubmatch(s); len(p) > 0 {
		op := map[string]string{"<": "<=", "<=": "<", ">": ">=", ">=": ">"}[p[2]]
		return p[1] + op + p[3]
	}
	if p := booleanGuard.FindStringSubmatch(s); len(p) > 0 {
		op := "!"
		if p[2] == "!" {
			op = ""
		}
		return p[1] + op + p[3]
	}
	return ""
}
func boundaryRepair(j core.Job, lines []string, allowed []int) (int, string) {
	if j.Mission.Checks == nil || j.Task.Role != "builder" || !j.Task.Grant.Edit || j.Checks != nil {
		return 0, ""
	}
	path := j.Mission.Checks.Path
	if !hasRead(j.Task, path) {
		return 0, ""
	}
	failed := map[string]bool{}
	tested := map[project.Edit]bool{}
	for _, a := range j.Artifacts {
		if a.Kind == "verdict" && !a.Passed && a.Verifies != "" {
			failed[a.Verifies] = true
		}
		if a.Kind == "patch" && len(a.Edits) == 1 {
			tested[a.Edits[0]] = true
		}
	}
	for i := len(j.Artifacts) - 1; i >= 0; i-- {
		a := j.Artifacts[i]
		if a.Kind != "patch" || !failed[a.ID] || len(a.Edits) != 1 || a.Edits[0].Path != path {
			continue
		}
		old := a.Edits[0].Before
		n := slices.Index(lines, old) + 1
		if n < 1 || !slices.Contains(allowed, n) || strings.Count(j.Snapshot.Files[path], old) != 1 {
			continue
		}
		line := alternateGuard(strings.TrimRight(old, "\r\n"))
		if line == "" {
			continue
		}
		e := project.Edit{Path: path, Before: old, After: styleFunctionLine(old, line)}
		if !tested[e] && j.Mission.Checks.Allows(j.Snapshot, []project.Edit{e}) {
			return n, line
		}
	}
	return 0, ""
}

// Offer bounded alternatives when a builder gets stuck repeating an invalid
// edit. The service uses the current source, owner brief and grades. No examples,
// expected values, fixture paths or prior selected solution are available.
type trial struct {
	Option      int    `json:"option"`
	Line        int    `json:"line"`
	Replacement string `json:"replacement"`
}

const ident = `[A-Za-z_$][A-Za-z0-9_$]*`

var (
	params     = regexp.MustCompile(`^[ \t]*(?:export[ \t]+)?function[ \t]+(` + ident + `)[ \t]*\(([ \ta-zA-Z0-9_$,]+)\)[ \t]*\{[ \t]*$`)
	parameter  = regexp.MustCompile(`^` + ident + `$`)
	scale      = regexp.MustCompile(`(?:^|[ \t])return[ \t]+([1-9][0-9]{0,5});$`)
	expression = regexp.MustCompile(`^return[ \t]+(?:(Math\.(?:round|floor|ceil)\(|Math\.(?:max|min)\([0-9]+,[ \t]*))?(` + ident + `)(?:[ \t]*([/+*-])[ \t]*(` + ident + `))?(\)?);$`)
)

// Keep both operands and their negations intact. Only offer this
// alternative for a two-parameter condition with no call or other expression.
var pairGuard = regexp.MustCompile(`^(if[ \t]*\([ \t]*!?([a-zA-Z_$][a-zA-Z0-9_$]*)[ \t]*)(&&|\|\|)([ \t]*!?([a-zA-Z_$][a-zA-Z0-9_$]*)[ \t]*\)[ \t]+return[ \t]+[^;]+;)$`)

// Widen or narrow a comparison by equality while preserving both
// operands. A call must already exist and name an approved helper. Keep
// its exact argument list, with no expressions, nested calls or literals.
var resultComparison = regexp.MustCompile(`^(return[ \t]+(` + ident + `)[ \t]*)(<=|>=|<|>)([ \t]*(?:` + ident + `|-?[0-9]+);)$`)
var helperComparison = regexp.MustCompile(`^(if[ \t]*\([ \t]*(` + ident + `)\([ \t]*(` + ident + `(?:[ \t]*,[ \t]*` + ident + `)*)[ \t]*\)[ \t]*)(<=|>=|<|>)([ \t]*(?:` + ident + `|-?[0-9]+)[ \t]*\)[ \t]+return[ \t]+[^;]+;)$`)

func togglePair(line string, args []string) string {
	p := pairGuard.FindStringSubmatch(line)
	if len(p) == 0 || p[2] == p[5] || !slices.Contains(args, p[2]) || !slices.Contains(args, p[5]) {
		return ""
	}
	op := "||"
	if p[3] == "||" {
		op = "&&"
	}
	return p[1] + op + p[4]
}

func compareOption(line string, args []string, helpers []project.FunctionTarget) string {
	if p := resultComparison.FindStringSubmatch(line); len(p) > 0 && slices.Contains(args, p[2]) {
		return p[1] + toggleBoundary(p[3]) + p[4]
	}
	p := helperComparison.FindStringSubmatch(line)
	if len(p) == 0 || !slices.ContainsFunc(helpers, func(h project.FunctionTarget) bool { return h.Function == p[2] }) {
		return ""
	}
	for _, s := range strings.Split(p[3], ",") {
		if !slices.Contains(args, strings.TrimSpace(s)) {
			return ""
		}
	}
	return p[1] + toggleBoundary(p[4]) + p[5]
}

// The only new literal a repair tool can insert is a short status word
// already quoted in the visible brief. It cannot supply an expression.
var briefLabel = regexp.MustCompile(`"([a-zA-Z][a-zA-Z0-9_-]{0,31})"|'([a-zA-Z][a-zA-Z0-9_-]{0,31})'`)
var statusGuard = regexp.MustCompile(`^(if[ \t]*\([ \t]*!?(` + ident + `)[ \t]*\)[ \t]+return[ \t]+)("[a-zA-Z][a-zA-Z0-9_-]{0,31}"|'[a-zA-Z][a-zA-Z0-9_-]{0,31}');$`)

func statusChoices(line string, args []string, brief string) []string {
	p := statusGuard.FindStringSubmatch(line)
	if len(p) == 0 || !slices.Contains(args, p[2]) {
		return nil
	}
	lit := p[3]
	var choices []string
	for _, label := range briefLabel.FindAllStringSubmatch(excerpt(brief, 1800), 16) {
		word := label[1] + label[2]
		if word != lit[1:len(lit)-1] {
			candidate := p[1] + lit[:1] + word + lit[:1] + ";"
			if !slices.Contains(choices, candidate) {
				choices = append(choices, candidate)
			}
		}
	}
	return choices
}

// A file owner on the first attempt can compare the current line with a
// boundary or Boolean alternative. A generated option is never mandatory.
func initialReview(j core.Job) bool {
	return fileReview(j) && j.Checks == nil && len(j.Artifacts) == 0 && j.Task.Failures == 0
}

func repairOptions(j core.Job) []trial {
	x, m := j.Task, j.Mission
	checked, displaced := checkedLines(j)
	first := initialReview(j)
	paired := m.PairStatements()
	stalled := displaced || (len(m.Helpers) > 0 || paired) && slices.ContainsFunc(j.Artifacts, func(a core.Artifact) bool {
		return a.Kind == "verdict" && !a.Passed && a.Scores != nil && a.Scores.Valid(false) && (paired || a.Scores.Candidate <= a.Scores.Baseline)
	})
	if m.Checks == nil || x.Role != "builder" || !x.Grant.Read || !x.Grant.Edit || !first && x.Failures < 1 && !stalled && len(checked) == 0 || j.Checks != nil || !hasRead(x, m.Checks.Path) {
		return nil
	}
	path := m.Checks.Path
	code := j.Snapshot.Files[path]
	if len(code) > 3200 {
		return nil
	}
	lines := strings.SplitAfter(code, "\n")
	_, _, complete := numberedFile(code)
	lines = lines[:min(len(lines), complete)]
	var args, factors []string
	var options []trial
	var size int
	used := map[project.Edit]bool{}
	for _, a := range j.Artifacts {
		if a.Kind == "patch" && len(a.Edits) == 1 {
			used[a.Edits[0]] = true
		}
	}
	for _, line := range lines {
		s := strings.TrimSpace(line)
		if p := params.FindStringSubmatch(s); len(p) > 0 && p[1] == m.Checks.Function {
			for _, token := range strings.Split(p[2], ",") {
				token = strings.TrimSpace(token)
				if parameter.MatchString(token) && len(args) < 8 {
					args = append(args, token)
				}
			}
		}
		if n := scale.FindStringSubmatch(s); len(n) > 0 && n[1] != "1" && !slices.Contains(factors, n[1]) {
			factors = append(factors, n[1])
		}
	}
	var local, quantities []string
	if paired && len(checked) > 0 {
		quantities = briefQuantities(j.Snapshot.Brief)
	}
	offer := func(i int, replacement string) {
		line := lines[i]
		if len(options) >= 8 || replacement == "" || size+len(replacement) > 720 {
			return
		}
		e := project.Edit{Path: path, Before: line, After: styleFunctionLine(line, replacement)}
		if used[e] || !m.Checks.Allows(j.Snapshot, []project.Edit{e}) {
			return
		}
		used[e] = true
		size += len(replacement)
		options = append(options, trial{len(options) + 1, i + 1, replacement})
	}
	for i, line := range lines {
		if !project.LocalStatement(line) || strings.Count(code, line) != 1 {
			continue
		}
		add := func(replacement string) { offer(i, replacement) }
		s := strings.TrimSpace(line)
		if first {
			add(compareOption(s, args, m.Helpers))
			add(togglePair(s, args))
			continue
		}
		// If two attempts were rejected before a verdict existed, use
		// the final retry for alternatives on the already read lines.
		if checked[line] || x.Failures >= 2 {
			for _, replacement := range numericChoices(s, args) {
				tried := false
				for e := range used {
					if e.Path == path && e.Before == line && compactArithmetic(e.After) == compactArithmetic(replacement) {
						tried = true
						break
					}
				}
				if !tried {
					add(replacement)
				}
			}
		}
		if paired && len(checked) > 0 {
			for _, replacement := range pairedChoices(s, args, local, quantities) {
				add(replacement)
			}
			if p := sumBinding.FindStringSubmatch(s); len(p) > 0 && slices.Contains(args, p[3]) && slices.Contains(args, p[5]) {
				local = append(local, p[2])
			}
		}
		if x.Failures < 1 && !stalled {
			continue
		}
		for _, replacement := range statusChoices(s, args, j.Snapshot.Brief) {
			add(replacement)
		}
		add(alternateGuard(s))
		add(compareOption(s, args, m.Helpers))
		if swap := togglePair(s, args); swap != "" {
			add(swap)
		}
		// Match a simple expression, optionally inside an existing rounding
		// function or clamp. Preserve that wrapper and all existing operands.
		p := expression.FindStringSubmatch(s)
		if len(p) == 0 || (p[1] != "") != (p[5] != "") || !slices.Contains(args, p[2]) || p[4] != "" && !slices.Contains(args, p[4]) {
			continue
		}
		emit := func(expr string) { add("return " + p[1] + expr + p[5] + ";") }
		base := p[2]
		if p[3] != "" {
			base += " " + p[3] + " " + p[4]
		}
		if p[3] == "/" || p[3] == "" {
			for _, n := range factors {
				emit(n + " * " + base)
			}
		}
		for _, arg := range args {
			if arg != p[2] && arg != p[4] {
				emit(base + " - " + arg)
				emit(base + " + " + arg)
			}
		}
	}
	// Once a local builder has had a rejection and can already ask
	// for a menu, fill unused slots with other bounded proposals.
	// Keep the empty-menu fallback on the final retry.
	info, authorized := m.BuilderCheck(x)
	extend := len(options) > 0 && len(options) < 8 && authorized && m.Mode == core.Local && m.LocalModel == core.DeviceModel &&
		m.Deliverable == "change" && !m.Publish && !m.AssignFiles && len(m.Helpers) == 0 &&
		len(m.Editable) == 1 && m.Editable[0] == info.Path && x.Parent != "" && x.Grant.Read &&
		x.Failures >= 1 && len(x.Needs) == 0 && len(x.Enables) == 0
	if (len(options) == 0 && x.Failures == 2 || extend) && checked != nil && !displaced &&
		!m.RequireCheck && len(m.Helpers) == 0 && !x.FirstObservation(m) &&
		complete >= len(strings.Split(strings.TrimSuffix(code, "\n"), "\n")) {
		retryProposals(lines, m.Checks.Function, j.Snapshot.Brief, func(i int, replacement string) {
			if strings.Count(code, lines[i]) != 1 {
				return
			}
			for e := range used {
				if e.Path == path && e.Before == lines[i] && compactArithmetic(e.After) == compactArithmetic(replacement) {
					return
				}
			}
			offer(i, replacement)
		})
	}
	return options
}
