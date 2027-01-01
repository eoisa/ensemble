package core

import (
	"regexp"
	"slices"
	"strings"
	"time"
)

// A reference is an exact lookup key. It is never navigated, normalized,
// logged in a query string or interpreted as a repository authorization.
type DeliveryQuery struct {
	Reference string `json:"reference"`
}

type DeliveryTrace struct {
	Mission  string          `json:"mission"`
	Revision int             `json:"revision"`
	Mode     string          `json:"mode"`
	Owner    string          `json:"owner"`
	State    string          `json:"state"`
	Snapshot string          `json:"snapshot"`
	Budget   int64           `json:"budget"`
	Spent    int64           `json:"spent"`
	Held     int64           `json:"held"`
	Rounds   []DeliveryRound `json:"rounds"`
}

// One round per distinct patch, even when a repair reuses the same PR.
type DeliveryRound struct {
	Number     int              `json:"number"`
	Matched    string           `json:"matched,omitempty"`
	Change     DeliveryChange   `json:"change"`
	Components []DeliveryChange `json:"components,omitempty"`
	Steps      []DeliveryStep   `json:"steps"`
}

type DeliveryStep struct {
	ID      string `json:"id"`
	Target  string `json:"target"`
	State   string `json:"state"`
	Attempt string `json:"attempt,omitempty"`
	Head    string `json:"head,omitempty"`
	Holdout *bool  `json:"ownerChecksPassed,omitempty"`
}

type DeliveryChange struct {
	Hash         string       `json:"hash"`
	Base         string       `json:"base"`
	Passed       bool         `json:"passed"`
	Scores       *CheckScores `json:"scores,omitempty"`
	Patch        DeliveryWork `json:"patch"`
	Verification DeliveryWork `json:"verification"`
}

type DeliveryWork struct {
	Artifact string               `json:"artifact"`
	Attempt  string               `json:"attempt"`
	Provider string               `json:"provider"`
	Executor string               `json:"executor,omitempty"`
	PoolTag  string               `json:"poolTag,omitempty"`
	Issued   time.Time            `json:"issued"`
	Created  time.Time            `json:"created"`
	Reserved int64                `json:"reserved"`
	Charged  int64                `json:"charged"`
	Input    string               `json:"inputDigest"`
	Request  string               `json:"requestDigest,omitempty"`
	Chain    []DeliveryAssignment `json:"chain"`
}

type DeliveryAssignment struct {
	Depth int    `json:"depth"`
	ID    string `json:"id"`
	Role  string `json:"role"`
}

var deliveryLink = regexp.MustCompile(`^(?:local://mission_[a-z0-9]{26}/(?:1-branch|2-pull-request|3-checks|4-issue)|https://github\.com/[a-zA-Z0-9-]+/[a-zA-Z0-9_.-]+/(?:tree/ensemble/mission_[a-z0-9]{26}|pull/[1-9][0-9]{0,18}(?:/checks)?|issues/[1-9][0-9]{0,18}#issuecomment-[1-9][0-9]{0,18}))$`)

var gitDeliveryHead = regexp.MustCompile(`^[0-9a-f]{40}$`)

// Check the shape of the stored target as well as equality with the
// operator's input. A syntactically valid reference of the wrong kind
// must never be shown as evidence for another action.
func matchesDelivery(m Mission, steps []Effect, i int) bool {
	e := steps[i]
	if len(e.Reference) > 512 || !deliveryLink.MatchString(e.Reference) {
		return false
	}
	if m.Mode == Local {
		return e.Reference == "local://"+m.ID+"/"+e.Target
	}
	if !gitDeliveryHead.MatchString(e.Head) {
		return false
	}
	repo, ok := strings.CutSuffix(steps[0].Reference, "/tree/ensemble/"+m.ID)
	if !ok || !strings.HasPrefix(repo, "https://github.com/") {
		return false
	}
	switch i {
	case 0:
		return true
	case 1:
		return strings.HasPrefix(e.Reference, repo+"/pull/") && !strings.HasSuffix(e.Reference, "/checks")
	case 2:
		return steps[1].Reference+"/checks" == e.Reference
	case 3:
		return strings.HasPrefix(e.Reference, repo+"/issues/")
	default:
		return false
	}
}

// Previous reads can remain relevant while the effect rows are being
// reused by a repair. Look up both sets under the same database snapshot.
const deliveryMissions = `
SELECT mission FROM (
 SELECT mission FROM ensemble.effects
 WHERE tenant=$1 AND space=$2 AND data ? 'reference'
 AND left(data->>'reference',512)=$3 AND data->>'reference'=$3
 UNION
 SELECT id FROM ensemble.missions
 WHERE tenant=$1 AND space=$2 AND data ? 'repairs'
 AND (data->'repairs') @> jsonb_build_array(jsonb_build_object($4::text,
                                     jsonb_build_object('reference',$3::text)))
) found LIMIT 2`

func (t *Tx) Delivery(in DeliveryQuery) (DeliveryTrace, error) {
	if !t.Actor.Security() {
		return DeliveryTrace{}, ErrDenied
	}
	ref := in.Reference
	if len(ref) > 512 || !deliveryLink.MatchString(ref) {
		return DeliveryTrace{}, invalid("use the complete recorded pull request, branch, checks or issue comment link")
	}
	// Only the three GitHub targets can have receipts from earlier rounds.
	label := "pull"
	switch {
	case strings.HasSuffix(ref, "/checks"):
		label = "check"
	case strings.Contains(ref, "/tree/ensemble/"):
		label = "branch"
	}
	ids := list[string](t, deliveryMissions, t.Tenant, t.Space, ref, label)
	if len(ids) != 1 {
		return DeliveryTrace{}, ErrMissing
	}
	m, err := t.Mission(ids[0])
	if err != nil || m.ID != ids[0] || m.Withheld >= m.Revision || t.openIncident(m.ID) || !t.sourcesClear(m) ||
		len(m.Repairs) > MaxCorrections || (m.Mode != Local && (m.Mode != Connected || !m.Publish)) ||
		(m.Mode == Local) != strings.HasPrefix(ref, "local://"+m.ID+"/") {
		return DeliveryTrace{}, ErrMissing
	}
	trace := DeliveryTrace{Mission: m.ID, Revision: m.Revision, Owner: m.Owner, Mode: m.Mode, State: m.State,
		Snapshot: m.Snapshot, Budget: m.Budget, Spent: m.Spent, Held: m.Held}
	matched := false
	add := func(steps []Effect) bool {
		round, ok := t.deliveryRound(m, len(trace.Rounds), steps, ref)
		if !ok {
			return false
		}
		matched = matched || round.Matched != ""
		trace.Rounds = append(trace.Rounds, round)
		return true
	}
	for _, previous := range m.Repairs {
		if previous.Branch.State != "confirmed" || previous.Pull.State != "confirmed" || previous.Check.State != "failed" ||
			!add([]Effect{previous.Branch, previous.Pull, previous.Check}) {
			return DeliveryTrace{}, ErrMissing
		}
	}
	steps := t.effects(m.ID)
	// While a repair is active, the live effects are still the last failed
	// round. Reporting them twice would attribute the old PR to fresh work.
	if len(steps) != 4 || steps[0].Artifact != m.Candidate || (m.Repairing && (len(m.Repairs) == 0 ||
		!samePublication(m, steps, len(m.Repairs)-1))) || (!m.Repairing && !add(steps)) || !matched {
		return DeliveryTrace{}, ErrMissing
	}
	return trace, t.failure
}

func (t *Tx) deliveryRound(m Mission, ordinal int, steps []Effect, ref string) (DeliveryRound, bool) {
	r := DeliveryRound{Number: ordinal + 1}
	var head string
	for i, e := range steps {
		if e.Target != publicationTargets[i] || e.Mission != m.ID || e.Revision != m.Revision || e.Round != ordinal ||
			e.Artifact != steps[0].Artifact || e.Verdict != steps[0].Verdict {
			return r, false
		}
		step := DeliveryStep{ID: e.ID, Target: e.Target, State: e.State, Attempt: e.Attempt, Head: e.Head}
		if e.Holdout != nil {
			step.Holdout = &e.Holdout.Passed
		}
		if e.State == "confirmed" || (e.State == "failed" && e.Target == "3-checks" && e.Reference != "") {
			if e.Attempt == "" || !matchesDelivery(m, steps, i) || e.Head == "" || (head != "" && head != e.Head) ||
				(i > 0 && steps[i-1].State != "confirmed") {
				return r, false
			}
			head = e.Head
			if e.Reference == ref {
				if r.Matched != "" {
					return r, false
				}
				r.Matched = e.Target
			}
		}
		r.Steps = append(r.Steps, step)
	}
	change, parts, ok := t.deliveryChange(m, steps[0].Artifact, steps[0].Verdict)
	if !ok || !change.Passed || len(parts) > 12 || (m.Mode == Local && head != "" && head != change.Hash) {
		return r, false
	}
	r.Change = change
	for _, p := range parts {
		part, _, ok := t.deliveryChange(m, p.Patch, p.Verdict)
		if !ok {
			return r, false
		}
		r.Components = append(r.Components, part)
	}
	return r, true
}

func (t *Tx) deliveryChange(m Mission, patchID, verdictID string) (DeliveryChange, []Component, bool) {
	p, v, err := t.assessed(m, patchID)
	if err != nil || v.ID != verdictID || p.Task == v.Task || p.Hash == "" || p.Base == "" {
		return DeliveryChange{}, nil, false
	}
	a, ok := t.deliveryWork(m, p)
	if !ok {
		return DeliveryChange{}, nil, false
	}
	b, ok := t.deliveryWork(m, v)
	if !ok {
		return DeliveryChange{}, nil, false
	}
	return DeliveryChange{Hash: p.Hash, Base: p.Base, Passed: v.Passed, Scores: v.Scores, Patch: a, Verification: b}, p.Parts, true
}

// Use the specific attempt stamped on the artifact. A task may have run
// again, so its current attempt, model, and reservation do not identify
// the author of an earlier result.
func (t *Tx) deliveryWork(m Mission, a Artifact) (DeliveryWork, bool) {
	var bill Expense
	e, err := t.Inputs(a.Author)
	if err != nil || e.Attempt != a.Author || e.ID != a.Author || e.Mission != m.ID || e.Task != a.Task || e.Revision != m.Revision ||
		!t.get("expenses", a.Author, &bill) || bill.Mission != m.ID || bill.Task != a.Task ||
		bill.Attempt != a.Author || bill.Provider != e.Provider || bill.State != "settled" || bill.Expired {
		return DeliveryWork{}, false
	}
	w := DeliveryWork{Artifact: a.ID, Attempt: a.Author, Provider: e.Provider, Executor: e.Executor, PoolTag: e.PoolTag,
		Issued: e.At, Created: a.Created, Reserved: bill.Reserved, Charged: bill.Charged, Input: e.InputDigest}
	if e.Request != nil {
		w.Request = e.Request.Digest
	}
	chain, ok := t.assignmentChain(m.ID, m.Revision, a.Task, &a)
	if !ok {
		return DeliveryWork{}, false
	}
	w.Chain = chain
	return w, true
}

func (t *Tx) assignmentChain(mission string, revision int, id string, artifact *Artifact) ([]DeliveryAssignment, bool) {
	var chain []DeliveryAssignment
	for depth := 0; depth < MaxDepth && id != ""; depth++ {
		var x Task
		if !t.get("tasks", id, &x) || x.ID != id || x.Mission != mission || x.Revision != revision {
			return nil, false
		}
		if depth == 0 && artifact != nil &&
			(artifact.Kind == "verdict" && !(x.Role == "verifier" && x.Grant.Verify) ||
				artifact.Kind == "patch" && !x.Grant.Edit && !(len(artifact.Parts) > 0 && x.Grant.Plan)) {
			return nil, false
		}
		if x.Depth < 1 || x.Depth > MaxDepth || (x.Depth == 1) != (x.Parent == "") ||
			x.Parent == "" && x.Role != "lead" || depth > 0 && chain[depth-1].Depth != x.Depth+1 {
			return nil, false
		}
		chain = append(chain, DeliveryAssignment{ID: id, Role: x.Role, Depth: x.Depth})
		id = x.Parent
	}
	if id != "" || len(chain) == 0 {
		return nil, false
	}
	slices.Reverse(chain)
	return chain, true
}
