package providers

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	// A count is eligible only inside one exact comparison to a
	// nonnegative integer. Preserve the branch, operator and returned label.
	integerGuard = regexp.MustCompile(`^(if[ \t]*\([ \t]*(` + ident + `)[ \t]*(?:===|!==)[ \t]*)(0|[1-9][0-9]{0,4})([ \t]*\)[ \t]+return[ \t]+(?:"[A-Za-z0-9_-]{1,32}"|'[A-Za-z0-9_-]{1,32}'|true|false);)$`)
	quantity     = regexp.MustCompile(`(?i)\b(?:two|three|four|five|six|seven|eight|nine|ten|[2-9]|[1-9][0-9]{1,2})\b`)
	sumBinding   = regexp.MustCompile(`^((?:const|let|var)[ \t]+(` + ident + `)[ \t]*=[ \t]*)(` + ident + `)([ \t]*[+-][ \t]*)(` + ident + `);$`)
	clampReturn  = regexp.MustCompile(`^(return[ \t]+Math\.)(min|max)(\([ \t]*(` + ident + `)[ \t]*,[ \t]*(` + ident + `)[ \t]*\);)$`)
)

// Derive at most two small positive factors from the owner's visible
// brief. Conversion through an integer prevents copying any expression.
func briefQuantities(brief string) []string {
	var factors []string
	words := []string{"two", "three", "four", "five", "six", "seven", "eight", "nine", "ten"}
	for _, token := range quantity.FindAllString(excerpt(brief, 1800), 8) {
		n, err := strconv.Atoi(token)
		if err != nil {
			i := slices.Index(words, strings.ToLower(token))
			if i < 0 {
				continue
			}
			n = i + 2
		}
		if n >= 2 && n <= 999 && !slices.Contains(factors, strconv.Itoa(n)) {
			factors = append(factors, strconv.Itoa(n))
			if len(factors) == 2 {
				break
			}
		}
	}
	return factors
}

func pairedChoices(line string, args, local, factors []string) []string {
	var result []string
	if p := integerGuard.FindStringSubmatch(line); len(p) > 0 && slices.Contains(args, p[2]) {
		n, _ := strconv.Atoi(p[3])
		for _, next := range []int{n - 1, n + 1} {
			if next >= 0 && next <= 99999 {
				result = append(result, p[1]+strconv.Itoa(next)+p[4])
			}
		}
	}
	if p := sumBinding.FindStringSubmatch(line); len(p) > 0 && p[3] != p[5] && slices.Contains(args, p[3]) && slices.Contains(args, p[5]) && !slices.Contains(args, p[2]) {
		for _, factor := range factors {
			result = append(result, p[1]+p[3]+p[4]+p[5]+" * "+factor+";", p[1]+p[3]+" * "+factor+p[4]+p[5]+";")
		}
	}
	bound := func(v string) bool { return slices.Contains(args, v) || slices.Contains(local, v) }
	if p := clampReturn.FindStringSubmatch(line); len(p) > 0 && p[4] != p[5] && bound(p[4]) && bound(p[5]) {
		wrap := "min"
		if p[2] == "min" {
			wrap = "max"
		}
		result = append(result, p[1]+wrap+p[3])
	}
	return result
}
