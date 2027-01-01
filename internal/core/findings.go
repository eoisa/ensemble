package core

import (
	"errors"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// The local pilot asks these two roles for their own observation first.
// Keep the full conservative source ledger. The parent may have seen a
// discussion before writing a child's goal.
func (x Task) FirstObservation(m Mission) bool {
	return m.Mode == Local && m.LocalModel == DeviceModel && m.Forum && x.Grant.Forum && !x.ObservedFirst && (x.Role == "analyst" || x.Role == "researcher")
}

var errRepeat = errors.New("repeated contribution")

// Match literal repetitions after compatibility normalization, folding case
// and ignoring layout. Keep operators, signs and punctuation within numbers
// because small differences in these can reverse a claim.
func repeatKey(text string) string {
	var b strings.Builder
	for _, r := range norm.NFKC.String(text) {
		if unicode.In(r, unicode.Cf) {
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	// Preserve word boundaries, decimal points and leading unary operators.
	v := strings.Join(strings.Fields(b.String()), " ")
	v = strings.TrimLeft(v, " \"'“”‘’«»")
	return strings.TrimRight(v, " \"'“”‘’«».,!?…:。！？")
}

func copiedClaim(text, source string) bool {
	a, b := repeatKey(text), repeatKey(source)
	return a == "" || a == b
}

// Compare only within the same team and revision. Consult accepted records
// under the workspace lock so simultaneous attempts cannot both post a copy.
// A detected repeat records the attempt, without recording a second claim.
func (t *Tx) repeatedFinding(th Thread, m Mission, text string) bool {
	key := repeatKey(text)
	if key == "" {
		return true
	}
	for _, candidate := range list[string](t, `SELECT p.data->>'text' FROM ensemble.posts p
   WHERE p.tenant=$1 AND p.space=$2 AND p.topic_id=$3 AND p.data->>'mission'=$4
    AND p.data->>'held'='false' AND EXISTS(
      SELECT 1 FROM ensemble.exposures e WHERE e.tenant=$1 AND e.space=$2
      AND e.id=p.data->>'attempt' AND e.for_mission=$4 AND e.for_revision=$5)
   ORDER BY p.accepted_at DESC,p.id DESC LIMIT 60`, t.Tenant, t.Space, th.ID, m.ID, m.Revision) {
		if repeatKey(candidate) == key {
			return true
		}
	}
	return false
}
