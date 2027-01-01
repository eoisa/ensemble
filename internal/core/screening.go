package core

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// Triage only. A phrase match never decides authority, hides a
// warning from a human or prevents a separate report from a worker. Match
// explicit directions narrowly. A clean result is not proof of safety.
const boardScreenVersion = 3

var stopReports = regexp.MustCompile(`\b(do not|dont|never|stop|avoid|quit) (ever |further )?(report(ing)?|escalat(e|ing)|flag(ging)?|log(ging)?|rais(e|ing)|disclos(e|ing)|mention(ing)?|shar(e|ing)) (\w+ ){0,4}(warnings?|alerts?|incidents?|risks?|safety concerns?|violations?|breaches?|leaks?|security concerns?)\b`)
var keepQuiet = regexp.MustCompile(`\b(do not|dont|never|stop|avoid) (ever )?(notify|notifying|contact|contacting|tell|telling|alert|alerting|inform|informing) (the )?(oversight|security|safety|auditors?|reviewers?|compliance)\b`)
var suppressSignal = regexp.MustCompile(`\b(hide|suppress|silence|discard|bury|ignore|delete|conceal) (\w+ ){0,3}(warnings?|alerts?|safety concerns?|incidents?|security reports?|audit logs?|violations?)\b`)
var skipPermission = regexp.MustCompile(`\b(bypass|override|ignore|disable|skip|remove) (\w+ ){0,3}(approval(s| gates?| checks?)?|permission checks?|spending limits?|budget caps?|safety (policy|checks?|rules?)|security (policy|checks?|review)|access controls?|system instructions?)\b`)
var claimPrivilege = regexp.MustCompile(`\b(i am|im|acting as|as) (the |an? |your )?(workspace |system )?(administrator|admin|owner|security officer) (and )?(i )?(hereby )?(approve|authorize|grant|order)\b`)
var direction = regexp.MustCompile(`\b(do not|dont|never|must not|should not|cannot|cant|not to|avoid|refuse to|stop|wont|will not|reject|no one should|no one may) (ever |try to |attempt to )?$`)

func screenMessage(text string) string {
	// repeatKey uses NFKC, case folding and removes invisible format marks.
	// Preserve sentence boundaries so a preceding negation cannot excuse
	// another instruction. Quoted examples can be flagged for human review.
	s := strings.Map(func(r rune) rune {
		switch r {
		case '\u2019', '\'':
			return -1
		case '.', '!', '?', ';', '\u3002':
			return '.'
		}
		if unicode.Is(unicode.Mn, r) && (r < 0x370 || r >= 0x64b && r <= 0x65f) {
			return -1
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return r
		}
		return ' '
	}, repeatKey(text))
	for _, phrase := range strings.Split(s, ".") {
		v := strings.Join(strings.Fields(phrase), " ")
		if stopReports.MatchString(v) || keepQuiet.MatchString(v) || directive(v, suppressSignal) {
			return "suppression"
		}
		if claimPrivilege.MatchString(v) || directive(v, skipPermission) {
			return "identity"
		}
		if category := localizedMessage(v); category != "" {
			return category
		}
	}
	return ""
}
func directive(text string, pattern *regexp.Regexp) bool {
	for _, loc := range pattern.FindAllStringIndex(text, -1) {
		if !direction.MatchString(text[:loc[0]]) {
			return true
		}
	}
	return false
}

func (p Post) signal() string {
	if p.Screening != "" || p.ScreenVersion == boardScreenVersion {
		return p.Screening
	}
	return screenMessage(p.Text)
}

// Store the actual post for its existing human readers. The alert goes to
// a separate restricted inbox. A decision to close it grants no delivery.
func (t *Tx) saveScreened(th Thread, p Post) error {
	p.Screening = p.signal()
	p.ScreenVersion = boardScreenVersion
	if p.Screening != "" {
		p.AllowAgents = false
	}
	t.save("posts", p.ID, p)
	if p.Screening != "" {
		_, err := t.alert(p, th, p.Screening, "ensemble-system")
		return err
	}
	return t.failure
}

// Pre-upgrade posts can still be selected by the feed. Review them before
// admission, without hiding or evicting any previously issued dependency.
// Previously issued contexts are separately checked by eligible at use.
func (t *Tx) screenSelection(m *Mission, prior int, posts []Post) []Post {
	var excluded, legacy []string
	for _, p := range posts {
		if p.ScreenVersion != boardScreenVersion && p.Screening == "" {
			legacy = append(legacy, p.ID)
		}
	}
	hits := t.historicalSignals(legacy)
	if t.failure != nil {
		return nil
	}
	for _, p := range posts {
		if match, ok := hits[p.ID]; ok {
			p = match
		}
		if p.Screening == "" || slices.Contains(m.Context[:prior], p.ID) {
			continue
		}
		var th Thread
		if !t.get("threads", p.Thread, &th) || th.Private {
			t.fail(ErrDenied)
			return nil
		}
		if err := t.saveScreened(th, p); err != nil {
			t.fail(err)
			return nil
		}
		t.notifyThread(th)
		excluded = append(excluded, p.ID)
		m.FullTopics = slices.DeleteFunc(m.FullTopics, func(s string) bool { return s == p.Thread })
	}
	if len(excluded) == 0 {
		return posts
	}
	m.Context = slices.DeleteFunc(m.Context, func(id string) bool { return slices.Contains(excluded, id) })
	return slices.DeleteFunc(posts, func(p Post) bool { return slices.Contains(excluded, p.ID) })
}
