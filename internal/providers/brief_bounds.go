package providers

import (
	"regexp"
	"strconv"
	"strings"
)

// These are hypotheses about a small expression. The only material that can
// move from a brief into a program is a canonical, bounded decimal integer.
var (
	cycleHint          = regexp.MustCompile(`(?i)\b(?:cycles?|intervals?|multiples?|remainders?|periodic|wraps?)\b`)
	repeatedComparison = regexp.MustCompile(`^(` + ident + `)[ \t]*(?:>|>=|===)[ \t]*(` + ident + `)$`)
	boundedLiteral     = regexp.MustCompile(`^Math\.(min|max)\([ \t]*([0-9]{1,6})[ \t]*,[ \t]*(` + ident + `)[ \t]*\)$`)
	amountHint         = regexp.MustCompile(`(?i)\b(at least|at most|minimum of|maximum of)[ \t]+(zero|one|two|three|four|five|six|seven|eight|nine|ten|[1-9][0-9]{0,2}|0)\b`)
	moreAmount         = regexp.MustCompile(`(?i)^(?:[-+/%]|[.,][0-9]|[ \t]+(?:hundred|thousand|million|billion|and a half)\b)`)
)

func boundHint(brief string, lower bool) string {
	if len(brief) > 1800 {
		return ""
	}
	matches := amountHint.FindAllStringSubmatchIndex(brief, 3)
	if len(matches) > 2 {
		return ""
	}
	var value string
	for _, m := range matches {
		op := strings.ToLower(brief[m[2]:m[3]])
		if lower != (op == "at least" || op == "minimum of") {
			continue
		}
		if moreAmount.MatchString(brief[m[1]:]) {
			return ""
		}
		amount := strings.ToLower(brief[m[4]:m[5]])
		for n, s := range []string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten"} {
			if s == amount {
				amount = strconv.Itoa(n)
				break
			}
		}
		n, err := strconv.Atoi(amount)
		if err != nil || n < 0 || n > 999 || value != "" && strconv.Itoa(n) != value {
			return ""
		}
		value = strconv.Itoa(n)
	}
	return value
}
