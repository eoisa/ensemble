package evaluation

import (
	"fmt"
	"strings"

	"github.com/dop251/goja"
	"github.com/eoisa/isa-harness/internal/project"
)

type result func(a, b, c bool, n int) bool
type candidateCode struct{ first, second string }

func changes() []Case {
	var out []Case
	add := func(id, goal, rule string, want result, options ...string) {
		c := Case{ID: id, Family: "sequential", Goal: goal, Brief: rule + "\nChoose a JavaScript replacement for the existing 'return false' in decide(a,b,c,n). The return value must be boolean."}
		if len(options) != 3 {
			panic("expected three alternatives")
		}
		for i, s := range options {
			c.candidates[i] = run(candidateCode{first: s}, want, nil)
		}
		out = append(out, c)
	}
	add("invite", "Make onboarding better.",
		"Valid invitations fail after sign-in. Accept exactly when a (the address matches), b (the account is a member) and the invite is under 30 days old (n is its age in days). Returning from sign-in (c) must not change the result.",
		func(a, b, c bool, n int) bool { return a && b && n < 30 },
		"a && b && n < 30", "a && (b || c) && n < 30", "a && b && !c && n <= 30")
	add("retry", "Keep unreliable imports moving.",
		"On success (a) never retry. A transient failure (b) may retry when n previous retries is below 2. A manual request (c) also permits a non-transient failure to retry, but only on the first failure (n equals 0). Retry whenever permitted.",
		func(a, b, c bool, n int) bool {
			if a {
				return false
			}
			if n == 0 {
				return b || c
			}
			return b && n == 1
		},
		"!a && (b || c) && n < 2", "!a && (b && n < 2 || c && n === 0)", "!a && b && (n < 2 || c)")
	add("digest", "Reduce unwanted notifications.",
		"Muted (a) always wins. Otherwise always deliver an urgent alert (b). A regular digest requires subscription (c) and at least 7 elapsed days (n).",
		func(a, b, c bool, n int) bool {
			if a {
				return false
			}
			if b {
				return true
			}
			return c && n >= 7
		},
		"!a && c && (b || n >= 7)", "b || !a && c && n >= 7", "!a && (b || c && n >= 7)")
	add("preview", "Keep an appropriate preview visible.",
		"A locked item (a) can be previewed only by the owner (b), who can always preview. On an unlocked item non-owners need both a preview grant (c) and at most 14 elapsed days (n).",
		func(a, b, c bool, n int) bool {
			if b {
				return true
			}
			if a {
				return false
			}
			return c && n <= 14
		},
		"b || !a && c && n <= 14", "(!a || b) && c && n <= 14", "b || (!a || c) && n < 14")
	add("prompt", "Show the reminder at the right moment.",
		"A dismissal (a) expires after 10 full days (n). Present the reminder only to unfinished users (b) without the feature (c). Show it to all such users except those with an unexpired dismissal.",
		func(a, b, c bool, n int) bool {
			if !b || c {
				return false
			}
			return n >= 10 || !a
		},
		"(!a || n > 10) && b && !c", "b && !c && (n >= 10 || !a)", "!a || n >= 10 && b && !c")
	add("reopen", "Fix the reopening window.",
		"A final archive (a) cannot reopen. Otherwise an admin (b) can reopen on days 0 through 30 inclusive (n). A ticket owner (c) can also reopen on days 1 through 7 inclusive. Permit exactly the union.",
		func(a, b, c bool, n int) bool {
			if a {
				return false
			}
			if b && n <= 30 {
				return true
			}
			return c && n >= 1 && n <= 7
		},
		"!a && (b && n < 30 || c && n >= 1 && n <= 7)", "!a && (b && n <= 30 || c && n <= 7)", "!a && (b && n <= 30 || c && n > 0 && n <= 7)")

	both := func(id, goal, rule string, first, second result, opts ...candidateCode) {
		c := Case{ID: id, Family: "integrated", Goal: goal, Brief: rule + "\nChoose both JavaScript replacements together. First returns x. Second receives x and the same original values a,b,c,n. Both booleans are observable and must be right. Both functions currently return false."}
		if len(opts) != 3 {
			panic("expected three alternatives")
		}
		for i, p := range opts {
			c.candidates[i] = run(p, first, second)
		}
		out = append(out, c)
	}
	both("seats", "Make the seat warning and action agree.",
		"Show a warning (x) to members (a) whose remaining seats (n) fall below 2. Offer upgrade (second) only for warned billing owners (b) who have not requested a quote (c).",
		func(a, b, c bool, n int) bool { return a && n < 2 }, func(a, b, c bool, n int) bool { return a && b && !c && n <= 1 },
		candidateCode{"a && n < 2", "x && b && !c"}, candidateCode{"a && n <= 2", "x && b && !c"}, candidateCode{"a && n < 2", "x && (b || !c)"})
	both("sync", "Show offline changes consistently.",
		"Show a pending badge (x) if dirty (a) or the pending count n is positive. Sync (second) is required when pending and online (b) unless a conflict is present (c). A conflict must not hide a pending badge.",
		func(a, b, c bool, n int) bool { return a || n > 0 }, func(a, b, c bool, n int) bool { return b && !c && (n != 0 || a) },
		candidateCode{"(a || n > 0) && !c", "x && b"}, candidateCode{"a || n > 0", "x && b && !c"}, candidateCode{"a || n > 0", "x && (b || !c)"})
	both("credit", "Surface usable travel credits.",
		"Show issued credits (a) that are either permanent (b) or have positive days left (n). Redemption (second) requires a visible credit and a verified traveler (c), even when permanent.",
		func(a, b, c bool, n int) bool {
			if !a {
				return false
			}
			return b || n > 0
		}, func(a, b, c bool, n int) bool { return c && a && (b || n != 0) },
		candidateCode{"a && (b || n > 0)", "x && c || b"}, candidateCode{"a && b || n > 0", "x && c"}, candidateCode{"a && (b || n > 0)", "x && c"})
	both("follow", "Separate following from email.",
		"Mark a project followed (x) if manually selected (a) or automatically subscribed (b) for its first 7 days (age n). Email every follower who is not muted (c), plus every manual follower at age zero even if muted.",
		func(a, b, c bool, n int) bool { return a || n < 7 && b }, func(a, b, c bool, n int) bool {
			if c {
				return a && n == 0
			}
			return a || b && n <= 6
		},
		candidateCode{"a || b && n < 7", "x && (!c || a && n === 0)"}, candidateCode{"(a || b) && n < 7", "x && (!c || a && n === 0)"}, candidateCode{"a || b && n < 7", "x && (!c || n === 0)"})
	both("banner", "Offer the correct session renewal.",
		"Display expiry (x) to signed-in users (a) with at most 10 minutes left (n), even when offline. Enable renewal when the banner is visible and connected (b), provided either time remains or recovery is enabled (c).",
		func(a, b, c bool, n int) bool { return a && n <= 10 }, func(a, b, c bool, n int) bool {
			if !a || !b || n > 10 {
				return false
			}
			return c || n != 0
		},
		candidateCode{"a && b && n <= 10", "x && (n > 0 || c)"}, candidateCode{"a && n <= 10", "x && b && (c || n > 0)"}, candidateCode{"a && n <= 10", "x && b && n > 0 || c"})
	both("pack", "Make the packing list match the pickup flow.",
		"Create a packing list (x) for paid orders (a) with at least one item (n) unless cancelled (b). Send a pickup notice for every valid pickup order (c) with a list and fewer than 15 items.",
		func(a, b, c bool, n int) bool { return a && n > 0 && !b }, func(a, b, c bool, n int) bool { return a && n >= 1 && n <= 14 && !b && c },
		candidateCode{"a && n > 0 && !b", "x && c && n <= 15"}, candidateCode{"a && n >= 1", "x && !b && c && n < 15"}, candidateCode{"a && n > 0 && !b", "x && c && n < 15"})
	return out
}

// Only the fixed literals above can reach this function. Apply all offered
// bundles to a clean base and execute both paths before any participant runs.
func run(code candidateCode, first, second result) Candidate {
	s := project.Snapshot{Name: "decision", Files: map[string]string{"first.js": "function first(a,b,c,n) { return false; }"}}
	edits := []project.Edit{{Path: "first.js", Before: "return false;", After: "return " + code.first + ";"}}
	label := "return " + code.first
	if second != nil {
		s.Files["second.js"] = "function second(x,a,b,c,n) { return false; }"
		edits = append(edits, project.Edit{Path: "second.js", Before: "return false;", After: "return " + code.second + ";"})
		label = "first: " + label + "; second: return " + code.second
	}
	next, diff, err := s.Apply(edits)
	if err != nil || strings.Count(diff, "+++ ") != len(edits) {
		panic(fmt.Sprintf("fixture edit: %v", err))
	}
	base := measure(s, first, second)
	if base.passed == base.checks {
		panic("baseline already passes")
	}
	c := measure(next, first, second)
	c.text = label
	return c
}

func measure(s project.Snapshot, first, second result) Candidate {
	vm := goja.New()
	var start func(bool, bool, bool, int) bool
	var finish func(bool, bool, bool, bool, int) bool
	for _, p := range s.Paths() {
		if _, err := vm.RunScript(p, s.Files[p]); err != nil {
			panic(err)
		}
	}
	if err := vm.ExportTo(vm.Get("first"), &start); err != nil {
		panic(err)
	}
	if second != nil {
		if err := vm.ExportTo(vm.Get("second"), &finish); err != nil {
			panic(err)
		}
	}
	r := Candidate{}
	check := func(actual, expected bool) {
		r.checks++
		if actual == expected {
			r.passed++
		}
	}
	for mask := 0; mask < 8; mask++ {
		a, b, c := mask&1 != 0, mask&2 != 0, mask&4 != 0
		for _, n := range []int{0, 1, 2, 3, 6, 7, 8, 9, 10, 11, 13, 14, 15, 16, 29, 30, 31, 100} {
			x := start(a, b, c, n)
			check(x, first(a, b, c, n))
			if second != nil {
				check(finish(x, a, b, c, n), second(a, b, c, n))
			}
		}
	}
	return r
}
