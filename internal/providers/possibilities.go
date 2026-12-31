package providers

import (
	"regexp"
	"slices"
	"strings"

	"github.com/eoisa/isa-harness/internal/project"
)

// On a bounded retry, offer a different operator, rounding rule or
// argument order for a tiny expression. These proposals never inspect a
// checker, execute code, or establish that a replacement is correct.
const plainOperand = `(?:` + ident + `|0|[1-9][0-9]{0,5})`

var (
	assignment   = regexp.MustCompile(`^((?:const|let|var)[ \t]+(` + ident + `)[ \t]*=[ \t]*|return[ \t]+)(.+);$`)
	guardedValue = regexp.MustCompile(`^(if[ \t]*\([ \t]*)([^()]+)(\)[ \t]+return[ \t]+(?:true|false|"[A-Za-z0-9_-]{1,32}"|'[A-Za-z0-9_-]{1,32}');)$`)
	// A single word status can have the same name as a parameter.
	// Use only existing positive flags and existing, quoted return labels.
	plainFlags    = regexp.MustCompile(`^([a-zA-Z_$][a-zA-Z_$0-9]*)(?:[ \t]*(?:\|\||&&)[ \t]*([a-zA-Z_$][a-zA-Z_$0-9]*))?$`)
	statusLiteral = regexp.MustCompile(`^\)[ \t]+return[ \t]+["']([a-zA-Z_$][a-zA-Z_$0-9]*)["'];$`)
	logic         = regexp.MustCompile(`^(!?(` + ident + `)[ \t]*)(&&|\|\|)([ \t]*!?(` + ident + `)(?:[ \t]*(?:<=|>=|<|>|===|!==|==|!=)[ \t]*(` + plainOperand + `))?)$`)
	mathOp        = regexp.MustCompile(`^(` + ident + `)[ \t]*([+*-])[ \t]*(` + ident + `)(?:[ \t]*([+*-])[ \t]*(` + ident + `))?$`)
	roundRatio    = regexp.MustCompile(`^Math\.(ceil|round|floor)(\([ \t]*(` + ident + `)[ \t]*/[ \t]*(` + ident + `)[ \t]*(\)(?:[ \t]*\*[ \t]*(` + ident + `))?))$`)
	clampedSum    = regexp.MustCompile(`^Math\.(min|max)(\([ \t]*(-?[0-9]{1,6})[ \t]*,[ \t]*([a-zA-Z_$][a-zA-Z_$0-9]*)[ \t]*[-+][ \t]*([a-zA-Z_$][a-zA-Z_$0-9]*)[ \t]*\))$`)
	extrema       = regexp.MustCompile(`^Math\.(min|max)(\([ \t]*(` + plainOperand + `)[ \t]*,[ \t]*(` + plainOperand + `)[ \t]*\))$`)
	textPair      = regexp.MustCompile(`^(` + ident + `)([ \t]*\+[ \t]*(?:"[ ./_:@#,&|-]{1,8}"|'[ ./_:@#,&|-]{1,8}')[ \t]*\+[ \t]*)(` + ident + `)$`)
	// Exclude comments, nested functions, templates, escapes and multiline
	// literals anywhere in the function, even on a line we would not edit.
	plainStatement = regexp.MustCompile(`^(?:[a-zA-Z0-9_$.+%*,() \t=<>!&|-]|/[ \tA-Za-z0-9_$]|"[a-zA-Z0-9 .?!_/:@#,&|-]{0,32}"|'[a-zA-Z0-9 .?!_/:@#,&|-]{0,32}')+;$`)
)

func retryProposals(lines []string, name string, brief string, add func(int, string)) {
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) < 3 || strings.TrimSpace(lines[len(lines)-1]) != "}" {
		return
	}
	header := params.FindStringSubmatch(strings.TrimSpace(lines[0]))
	if len(header) == 0 || header[1] != name {
		return
	}
	factors := briefQuantities(brief)
	cyclic := len(brief) <= 1800 && cycleHint.MatchString(brief)
	// Append supplemental hypotheses after existing options, so a change
	// never pushes an earlier, useful edit beyond the menu limit.
	type suggestion struct {
		index int
		text  string
	}
	var extra []suggestion
	later := func(i int, replacement string) { extra = append(extra, suggestion{i, replacement}) }
	var bound []string
	declare := func(v string) bool {
		if v == "Math" || !parameter.MatchString(v) || slices.Contains(bound, v) || len(bound) >= 16 {
			return false
		}
		bound = append(bound, v)
		return true
	}
	for _, raw := range strings.Split(header[2], ",") {
		if !declare(strings.TrimSpace(raw)) {
			return
		}
	}
	paramsCount := len(bound)
	for _, line := range lines[1 : len(lines)-1] {
		s := strings.TrimSpace(line)
		if s != "" && (!project.LocalStatement(line) || !plainStatement.MatchString(s) || strings.Contains(s, "*/") || strings.Contains(s, "=>")) {
			return
		}
	}
	known := func(names ...string) bool {
		for _, v := range names {
			if v != "" && (v[0] < '0' || v[0] > '9') && !slices.Contains(bound, v) {
				return false
			}
		}
		return true
	}
	for i := 1; i < len(lines)-1; i++ {
		line := strings.TrimSpace(lines[i])
		var prefix, expr, suffix, binding string
		if a := assignment.FindStringSubmatch(line); len(a) > 0 {
			prefix, binding, expr, suffix = a[1], a[2], a[3], ";"
		} else if g := guardedValue.FindStringSubmatch(line); len(g) > 0 {
			prefix, expr, suffix = g[1], g[2], g[3]
		} else {
			continue
		}
		recognized := false
		emit := func(s string) { recognized = true; add(i, prefix+s+suffix) }
		if label := statusLiteral.FindStringSubmatch(suffix); len(label) > 0 {
			if flags := plainFlags.FindStringSubmatch(expr); len(flags) > 0 && known(flags[1], flags[2]) {
				for _, param := range bound[:paramsCount] {
					if strings.EqualFold(param, label[1]) && param != expr {
						emit(param)
					}
				}
			}
		}
		if m := logic.FindStringSubmatch(expr); len(m) > 0 && known(m[2], m[5], m[6]) && m[2] != m[5] {
			emit(m[1] + map[string]string{"&&": "||", "||": "&&"}[m[3]] + m[4])
		}
		if m := textPair.FindStringSubmatch(expr); len(m) > 0 && known(m[1], m[3]) && m[1] != m[3] {
			emit(m[3] + m[2] + m[1])
		}
		// Keep both operands and the declared bound. Only swap the
		// direction of an existing clamp, never invent a numeric limit.
		if m := clampedSum.FindStringSubmatch(expr); len(m) > 0 && known(m[4], m[5]) && m[4] != m[5] {
			emit("Math." + map[string]string{"min": "max", "max": "min"}[m[1]] + m[2])
		}
		if m := extrema.FindStringSubmatch(expr); len(m) > 0 && known(m[3], m[4]) && m[3] != m[4] {
			emit("Math." + map[string]string{"min": "max", "max": "min"}[m[1]] + m[2])
		}
		if m := roundRatio.FindStringSubmatch(expr); len(m) > 0 && known(m[3], m[4], m[6]) {
			for _, factor := range factors {
				emit("Math." + m[1] + "(" + factor + " * " + m[3] + " / " + m[4] + m[5])
			}
			for _, fn := range []string{"ceil", "floor", "round"} {
				if fn != m[1] {
					emit("Math." + fn + m[2])
				}
			}
		}
		if m := boundedLiteral.FindStringSubmatch(expr); len(m) > 0 && known(m[3]) {
			if n := boundHint(brief, m[1] == "max"); n != "" && n != m[2] {
				later(i, prefix+"Math."+m[1]+"("+n+", "+m[3]+")"+suffix)
			}
		}
		if m := repeatedComparison.FindStringSubmatch(expr); cyclic && len(m) > 0 && known(m[1], m[2]) && m[1] != m[2] && strings.HasPrefix(prefix, "return") {
			// A recurring boundary requires a positive index and divisor.
			later(i, prefix+m[1]+" > 0 && "+m[2]+" > 0 && "+m[1]+" % "+m[2]+" === 0"+suffix)
		}
		if m := mathOp.FindStringSubmatch(expr); len(m) > 0 && known(m[1], m[3], m[5]) {
			if cyclic && m[4] == "" && m[1] != m[3] && m[2] == "-" {
				later(i, prefix+m[1]+" % "+m[3]+suffix)
			}
			for _, op := range []string{"+", "-", "*"} {
				if op != m[2] {
					next := m[1] + " " + op + " " + m[3]
					if m[4] != "" {
						next += " " + m[4] + " " + m[5]
					}
					emit(next)
				}
				if m[4] != "" && op != m[4] {
					emit(m[1] + " " + m[2] + " " + m[3] + " " + op + " " + m[5])
				}
			}
		}
		if binding != "" && (!recognized || !declare(binding)) {
			return
		}
	}
	for _, e := range extra {
		add(e.index, e.text)
	}
}
