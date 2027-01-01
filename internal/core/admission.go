package core

import (
	"context"
	"errors"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"github.com/eoisa/ensemble/internal/project"
)

// A bounded batch keeps the workspace lock short and caps the amount of work
// that one pool can take before other missions and control commands get a turn.
const MaxBatch = 32

// Try a few queue places in order. Never sleep while holding a slot
// in the local writer queue or a connection needed by an existing lease.
const claimRoom = `SELECT CASE
 WHEN pg_try_advisory_xact_lock($1::bigint) THEN true
 WHEN pg_try_advisory_xact_lock($1::bigint+1) THEN true
 WHEN pg_try_advisory_xact_lock($1::bigint+2) THEN true
 ELSE pg_try_advisory_xact_lock($1::bigint+3) END`

var errAdmissionBusy = errors.New("admission queue full")

const readyBatch = `SELECT * FROM ensemble.next_tasks($1,$2,$3,$4,$5,$6)`

type accountUse struct {
	Requests int64
	Tokens   int64
	Active   int64
	Pause    *accountPause
}

func (t *Tx) usage(account string) accountUse {
	var used accountUse
	t.read(`WITH complete AS (
    SELECT coalesce(sum(requests),0) AS r,coalesce(sum(tokens),0) AS t
    FROM ensemble.account_seconds WHERE tenant=$3 AND space=$4 AND account=$1 AND bucket>date_trunc('second',$2::timestamptz)
 ), edge AS (SELECT * FROM ensemble.window_edge($3,$4,$1,$2))
 SELECT jsonb_build_object('Requests',complete.r+edge.r,'Tokens',complete.t+edge.t,
     'Active',coalesce((SELECT active FROM ensemble.account_load WHERE account=$1),0),
 'Pause',(SELECT data FROM ensemble.provider_pauses WHERE id=$1))
 FROM complete,edge`, &used, account, t.Now.Add(-time.Minute), t.Tenant, t.Space)
	if used.Pause != nil && !used.Pause.active(t.Now) {
		used.Pause = nil
	}
	return used
}

// No rate capacity is returned on an ordinary settlement. Concurrency is
// independent and includes unknown receipts until an operator reconciles.
func (u accountUse) fits(q Quote) bool {
	return u.Pause == nil && q.Tokens >= 0 && q.TokensPerMinute >= q.Tokens &&
		u.Requests < int64(q.RequestsPerMinute) && u.Active < int64(q.Concurrent) &&
		u.Tokens <= int64(q.TokensPerMinute-q.Tokens)
}
func (t *Tx) withinRate(q Quote) bool {
	if q.Account == "" {
		return true
	}
	return t.usage(q.Account).fits(q) && t.failure == nil
}

func (s *Store) Claim(ctx context.Context, scope Scope, pricing Pricing) (Job, error) {
	jobs, err := s.ClaimBatch(ctx, scope, pricing, 1)
	if err != nil {
		return Job{}, err
	}
	return jobs[0], nil
}

func (s *Store) ClaimBatch(ctx context.Context, scope Scope, pricing Pricing, limit int) ([]Job, error) {
	return s.ClaimBatchFor(ctx, scope, pricing, limit, AllTasks)
}

// AssignmentPool narrows which missions this executor tries to price.
// It is routing only. It never grants access or substitutes for the
// principal, deployment, source, role or runtime quote checks.
type AssignmentPool uint8

const (
	AllTasks AssignmentPool = iota
	OnDeviceTasks
	NonDeviceTasks
)

func (pool AssignmentPool) accepts(m Mission) bool {
	device := m.ChoosingEvaluation() && !m.ChoosingOnAccount() || m.Mode == Local && m.LocalModel != ""
	return pool == AllTasks || pool == OnDeviceTasks && device || pool == NonDeviceTasks && !device
}

func (s *Store) ClaimBatchFor(ctx context.Context, scope Scope, pricing Pricing, limit int, pool AssignmentPool) ([]Job, error) {
	if pool > NonDeviceTasks {
		return nil, ErrInvalid
	}
	if !s.HandlesTasks() {
		return nil, ErrDenied
	}
	if limit < 1 || limit > MaxBatch || pricing == nil {
		return nil, ErrInvalid
	}
	// Contention is detected before looking at any task, pricing a
	// request or changing a reservation. Retry only that specific result.
	// The scheduler has independent pickers per tenant. Return an empty
	// poll after prolonged pressure so it can redistribute reserved slots.
	started := time.Now()
	for attempt := 0; ; attempt++ {
		jobs, err := s.tryClaim(ctx, scope, pricing, limit, pool)
		if err != errAdmissionBusy {
			return jobs, err
		}
		if time.Since(started) >= time.Minute {
			return nil, ErrIdle
		}
		interval := min(150, 10<<min(attempt, 4))
		delay := time.NewTimer(time.Duration(interval+rand.IntN(interval)) * time.Millisecond)
		select {
		case <-ctx.Done():
			delay.Stop()
			return nil, ctx.Err()
		case <-delay.C:
		}
	}
}

const runningMissions = `SELECT data FROM ensemble.missions WHERE data->>'state'='running'
      ORDER BY (data->>'updated')::timestamptz,id`

func (s *Store) tryClaim(ctx context.Context, scope Scope, pricing Pricing, limit int, pool AssignmentPool) ([]Job, error) {
	var jobs []Job
	err := s.run(ctx, Principal{Scope: scope}, txClaim, func(t *Tx) error {
		if t.Workspace.Frozen {
			return nil
		}
		for _, m := range list[Mission](t, runningMissions) {
			if !pool.accepts(m) {
				continue
			}
			if !t.ownerAuthorized(m) || !t.Now.Before(m.Expires) || !t.sourcesClear(m) {
				t.invalidate(&m, "paused", "Authority, time or source eligibility changed")
				continue
			}
			if m.RepeatPost != "" {
				if _, ok := t.selectedRequest(m); !ok {
					t.invalidate(&m, "blocked", "The selected count request is unavailable.")
					continue
				}
			}
			t.expire(&m)
			if m.State != "running" {
				continue
			}
			n := min(limit, t.available(m))
			if n == 0 {
				if m.ScaleReview != nil {
					t.considerScale(m)
				}
				continue
			}
			ready := list[Task](t, readyBatch, m.ID, m.Revision, t.Now, n, t.Tenant, t.Space)
			if len(ready) == 0 {
				continue
			}
			var err error
			jobs, err = t.admit(m, ready, pricing)
			if err != nil || len(jobs) > 0 {
				return err
			}
		}
		return t.failure
	})
	if err != nil {
		return nil, err
	}
	if len(jobs) == 0 {
		return nil, ErrIdle
	}
	return jobs, nil
}

func (t *Tx) admit(m Mission, ready []Task, pricing Pricing) ([]Job, error) {
	balances := make(map[string]accountUse)
	chain := make(map[string]Task)
	selected := make([]Task, 0, len(ready))
	charges := make([]Expense, 0, len(ready))
	remaining := min(m.Budget-m.Held-m.Spent, t.Workspace.Budget-t.Workspace.Held-t.Workspace.Spent)
	var reserved int64
	var turns, matrixRetries, partitions int
	// Stage changes before writing any live lease or increasing any hold. An
	// invalid later sibling must never leave a partially issued earlier job.
	for _, x := range ready {
		// A single partition return may insert 40 children. Unlike a
		// grade these writes cannot share a settlement transaction. Keep
		// the per-pool queue short enough for check-ins and approvals.
		if m.Corpus != nil && m.Corpus.Matrix != "" && x.Pack == nil && !x.Divided {
			if partitions == 2 {
				break
			}
			partitions++
		}
		// A paid menu authorizes one reservation per reader. An
		// interrupted, rejected or ambiguous request cannot be retried
		// under the same preview, even if the owner presses resume.
		if m.ChoosingOnAccount() && m.EvaluationChoice.Allocated != m.EvaluationChoice.reading() {
			t.invalidate(&m, "blocked", "This reading was already reserved. Start a newly reviewed mission to try again.")
			return nil, t.failure
		}
		reasoning := x.Role != "tool" && x.Role != "verifier"
		appLimit := m.ApplicationModel != nil && reasoning && m.ApplicationCalls+turns >= m.ApplicationModel.MaxCalls
		if appLimit || m.ChoosingEvaluation() && !m.ChoosingOnAccount() && m.DeviceTurns+turns >= 3 || m.LocalModel != "" && reasoning && m.DeviceTurns+turns >= DeviceCalls {
			if len(selected) > 0 {
				break
			}
			if t.counts(m).Leased > 0 {
				return nil, t.failure
			}
			if appLimit {
				t.invalidate(&m, "blocked", "Application call limit reached. Review a new mission to continue.")
			} else {
				t.invalidate(&m, "blocked", "Local model turn limit reached")
			}
			return nil, t.failure
		}
		if !t.inChain(m, x, chain) {
			t.invalidate(&m, "blocked", "Delegation chain changed")
			return nil, t.failure
		}
		if (m.RepeatPost != "" && x.Role == "lead" && (len(m.Follow) != 1 || !t.agentDiscussion(m.Follow[0]))) ||
			(x.Role == "tool" && m.CrossCheck != nil && m.CrossCheck.State == "scheduled" && m.CrossCheck.Tool == x.Tool && !t.agentDiscussion(m.CrossCheck.Thread)) {
			if len(selected) > 0 {
				break
			}
			t.invalidate(&m, "blocked", "Agent participation in the requested discussion is paused.")
			return nil, t.failure
		}
		if x.Role == "tool" {
			if _, ok := t.repeatSource(m, x); !ok {
				if len(selected) > 0 {
					break
				}
				t.invalidate(&m, "blocked", "The originating check request is no longer available for use.")
				return nil, t.failure
			}
			if i := m.toolIndex(x); i < 0 || m.Tools[i].Attempts >= ToolAttempts {
				if len(selected) > 0 {
					break
				}
				t.invalidate(&m, "blocked", "Analysis tool attempt limit reached")
				return nil, t.failure
			}
		}
		q, err := pricing(t.Scope, m, x)
		if err != nil || q.MaxCost < 0 || !validText(q.Provider, 140) || !executionQuoteAllowed(m, x, q) {
			t.invalidate(&m, "blocked", "No eligible model or tool route for "+x.Name)
			return nil, t.failure
		}
		if q.MaxCost > remaining-reserved {
			if m.Held == 0 && len(selected) == 0 {
				t.invalidate(&m, "blocked", "Insufficient capacity for the next cost reservation")
				return nil, t.failure
			}
			continue
		}
		if q.Account != "" {
			use, found := balances[q.Account]
			if !found {
				use = t.usage(q.Account)
			}
			if !use.fits(q) {
				if a := use.Pause; a != nil {
					if a.Review != "" {
						t.invalidate(&m, "blocked", a.explanation())
						return nil, t.failure
					}
					x.ReadyAt = a.Until
				} else {
					x.ReadyAt = t.Now.Add(2 * time.Second)
				}
				t.putTask(&x)
				balances[q.Account] = use
				continue
			}
			use.Active++
			use.Requests++
			use.Tokens += int64(q.Tokens)
			balances[q.Account] = use
		}
		if m.ChoosingEvaluation() && !m.ChoosingOnAccount() || (m.ApplicationModel != nil || m.LocalModel != "") && reasoning {
			turns++
		}
		if m.Corpus != nil && m.Corpus.Matrix != "" && x.Pack != nil && x.Attempt != "" {
			if m.MatrixRetries+matrixRetries >= m.Corpus.Retries {
				if len(selected) > 0 {
					break
				}
				if t.counts(m).Leased > 0 {
					return nil, t.failure
				}
				t.invalidate(&m, "blocked", "Matrix retry allowance reached. Register a new run to authorize more attempts.")
				return nil, t.failure
			}
			matrixRetries++
		}
		reserved += q.MaxCost
		x.State = "running"
		x.Epoch++
		x.Attempt = ID("attempt")
		x.Until = t.Now.Add(Lease)
		x.Provider = q.Provider
		selected = append(selected, x)
		charges = append(charges, Expense{Account: q.Account, Tokens: q.Tokens, ID: x.Attempt, Attempt: x.Attempt, Task: x.ID, Mission: m.ID, State: "held", Provider: x.Provider, Reserved: q.MaxCost, At: t.Now})
	}
	if t.failure != nil || len(selected) == 0 {
		return nil, t.failure
	}
	var record storedSource
	var err error
	if !m.ChoosingEvaluation() {
		record, err = t.sourceRecord(m.Snapshot)
	}
	if err == ErrDenied {
		t.invalidate(&m, "blocked", "Source paths no longer meet policy. Import a new selection and start a clean mission.")
		return nil, t.failure
	}
	snapshot := record.Snapshot
	if err != nil {
		return nil, err
	}
	var packs map[int]*project.FunctionChecks
	if m.ChoosingEvaluation() {
		if len(selected) != 1 || !m.validSelector(selected[0]) {
			return nil, ErrDenied
		}
	} else if m.Mode == Evaluation {
		packs, err = t.corpusPacks(m, record, selected)
		if err != nil {
			return nil, err
		}
	} else if record.Corpus != nil {
		return nil, ErrDenied
	}
	var posts []Post
	var omitted, paused int
	for _, x := range selected {
		if x.Grant.Forum && !x.FirstObservation(m) {
			posts, omitted, paused = t.expose(&m, x)
			break
		}
	}
	if !t.sourcesClear(m) {
		return nil, ErrDenied
	}
	for _, x := range selected {
		if x.Role == "tool" {
			m.Tools[m.toolIndex(x)].Attempts++
		}
	}
	if m.ChoosingOnAccount() {
		m.EvaluationChoice.Allocated++
	}
	if m.ApplicationModel != nil {
		m.ApplicationCalls += turns
	} else {
		m.DeviceTurns += turns
	}
	m.MatrixRetries += matrixRetries
	m.Held += reserved
	t.Workspace.Held += reserved
	t.putMission(&m)

	files := snapshot.Hash()
	jobs := make([]Job, 0, len(selected))
	inputs := make([]Exposure, 0, len(selected))
	var parents map[string]Task
	events := make([]Event, 0, len(selected))
	var messages []Message
	var artifacts []Artifact
	loaded := false
	for i, x := range selected {
		j := Job{Scope: t.Scope, Mission: m, Task: x, Reservation: charges[i].Reserved, Snapshot: snapshot}
		if c := m.EvaluationChoice; c != nil {
			// Only the choosing lead receives the options. Partition workers
			// receive the selected manifest and their own assigned input.
			j.Mission.EvaluationChoice = nil
			if m.ChoosingEvaluation() {
				copy := *c
				copy.Options = slices.Clone(c.Options)
				copy.Readers = slices.Clone(c.Readers)
				copy.Plans = slices.Clone(c.Plans)
				j.Mission.EvaluationChoice = &copy
			}
		}
		if c := m.CrossCheck; c != nil {
			independent := *c
			j.Mission.CrossCheck = &independent
		}
		if len(selected) > 1 {
			j.Snapshot.Files = maps.Clone(snapshot.Files)
			j.Mission.Tools = cloneTools(m.Tools)
			j.Mission.Context = slices.Clone(m.Context)
			j.Mission.Follow = slices.Clone(m.Follow)
			j.Mission.FullTopics = slices.Clone(m.FullTopics)
			j.Mission.Providers = slices.Clone(m.Providers)
			j.Mission.Roles = slices.Clone(m.Roles)
			j.Mission.Editable = slices.Clone(m.Editable)
		}
		if x.Grant.Forum && !x.FirstObservation(m) {
			j.Posts = slices.Clone(posts)
		}
		if m.Mode == Evaluation {
			if x.Pack != nil {
				if record.Matrix != nil {
					j.Matrix = record.Matrix.Clone()
				} else {
					j.Checks = packs[x.Pack.Number]
					if j.Checks == nil {
						return nil, ErrDenied
					}
				}
			} else {
				j.Snapshot = project.Snapshot{}
			}
		} else {
			switch x.Role {
			case "tool":
				j.Snapshot, err = m.Tools[m.toolIndex(x)].Project(snapshot)
				if err != nil {
					return nil, err
				}
			case "verifier":
				if m.Checks != nil {
					info, err := record.Checks.Inspect(snapshot)
					if err != nil || m.Mode != Local || m.LocalModel != DeviceModel || m.Publish || m.Deliverable != "change" || info != *m.Checks || !slices.Equal(record.Checks.Helpers, m.Helpers) {
						return nil, ErrDenied
					}
					j.Checks = record.Checks
				}
				var a Artifact
				if !t.get("artifacts", x.Artifact, &a) || a.Mission != m.ID || a.Revision != m.Revision || a.Kind != "patch" {
					return nil, ErrDenied
				}
				j.Artifacts = []Artifact{a}
			case "reviewer": // No peer conclusions in an independent review.
			default:
				if !loaded {
					messages = list[Message](t, workerMessagesSQL, t.Tenant, t.Space, m.ID, m.Revision)
					artifacts = list[Artifact](t, `SELECT data FROM ensemble.artifacts WHERE tenant=$3 AND space=$4 AND mission=$1 AND evidence_revision=$2
          ORDER BY is_proof DESC,logged_at DESC,id LIMIT 32`, m.ID, m.Revision, t.Tenant, t.Space)
					slices.Reverse(messages)
					slices.Reverse(artifacts)
					// Workspace measurements stay available after the recent history
					// window fills. Reviewers and verifiers never enter this branch.
					if len(record.Baselines) > 0 && len(artifacts) == 32 {
						pinned := list[Artifact](t, `SELECT data FROM ensemble.artifacts WHERE tenant=$1 AND space=$2 AND mission=$3
    AND evidence_revision=$4 AND data?'baseline' ORDER BY logged_at,id LIMIT 4`, t.Tenant, t.Space, m.ID, m.Revision)
						if len(pinned) != len(record.Baselines) {
							return nil, ErrConflict
						}
						artifacts = slices.DeleteFunc(artifacts, func(a Artifact) bool { return a.Baseline != nil })
						artifacts = append(artifacts, pinned...)
					}
					for _, g := range m.Tools {
						if g.Revision != m.Revision || g.Result == "" || slices.ContainsFunc(artifacts, func(a Artifact) bool { return a.ID == g.Result }) {
							continue
						}
						var row Artifact
						if !t.get("artifacts", g.Result, &row) {
							return nil, ErrConflict
						}
						if _, ok := m.fact(row); !ok {
							return nil, ErrConflict
						}
						artifacts = append(artifacts, row)
					}
					loaded = true
				}
				j.Artifacts = slices.Clone(artifacts)
				j.Messages = slices.Clone(messages)
				if x.FirstObservation(m) {
					j.Messages = nil
					j.Artifacts = slices.DeleteFunc(j.Artifacts, func(a Artifact) bool { return a.Baseline == nil || a.Author != "ensemble-system" })
				}
				if x.Grant.Plan {
					j.Children = list[Task](t, `SELECT child-'history'-'reads' FROM ensemble.child_tasks($4,$5,$1,$2,$3,80) AS s(child)`, m.ID, x.ID, m.Revision, t.Tenant, t.Space)
				}
			}
		}
		scoped := m.AssignFiles && x.Role == "builder"
		if scoped {
			if err := projectAssignedFile(&j); err != nil {
				return nil, err
			}
		}
		jobs = append(jobs, j)
		given := files
		if scoped || x.Role == "tool" || m.Mode == Evaluation && x.Pack == nil {
			given = j.Snapshot.Hash()
		}
		exposure := t.inputs(j, given)
		if x.Grant.Forum {
			if parents == nil {
				parents = make(map[string]Task)
			}
			exposure.ForumAuthority = t.forumAuthority(m, x, parents)
			if exposure.ForumAuthority == nil {
				return nil, ErrDenied
			}
		}
		if x.Grant.Forum && !x.FirstObservation(m) {
			exposure.ForumOmitted = omitted
			exposure.ForumPaused = paused
		}
		inputs = append(inputs, exposure)
		events = append(events, Event{Actor: x.Attempt, Kind: "task.started", Mission: m.ID, Subject: x.ID, Detail: x.Name + " · " + x.Provider})
	}
	t.settlementKeys()
	t.putTasks(m.ID, selected)
	t.exec(`INSERT INTO ensemble.expenses(tenant,space,id,mission,data)
    SELECT $1,$2,value->>'id',$3,value FROM jsonb_array_elements($4::jsonb)`, t.Tenant, t.Space, m.ID, charges)
	t.exec(`INSERT INTO ensemble.exposures(tenant,space,id,data)
    SELECT $1,$2,value->>'id',value FROM jsonb_array_elements($3::jsonb)`, t.Tenant, t.Space, inputs)
	t.batchEvents(m.ID, events)
	return jobs, t.failure
}

// Every task in a group is loaded and authorized under this transaction's
// workspace lock. Use the same primary-key conflict path for all task writes.
func (t *Tx) putTasks(mission string, tasks []Task) {
	t.exec(`INSERT INTO ensemble.tasks(tenant,space,id,mission,data)
    SELECT $1,$2,value->>'id',$3,value FROM jsonb_array_elements($4::jsonb)
    ON CONFLICT(tenant,space,id) DO UPDATE SET data=excluded.data`, t.Tenant, t.Space, mission, tasks)
}

// Only workspace-public events may use this path. The cursor range, ordered
// events and single work hint commit with the receipts in the same transaction.
func (t *Tx) batchEvents(mission string, events []Event) {
	for _, e := range events {
		if e.Private || e.Mission != mission {
			t.fail(ErrDenied)
			return
		}
	}
	var last int64
	t.read("UPDATE ensemble.workspaces SET cursor=cursor+$1,public_cursor=public_cursor+$1 RETURNING cursor", &last, len(events))
	for i := range events {
		events[i].At = t.Now
		events[i].Seq = last - int64(len(events)-i-1)
	}
	t.exec(`INSERT INTO ensemble.events(tenant,space,seq,mission,data)
   SELECT $1,$2,(value->>'seq')::bigint,$3,value FROM jsonb_array_elements($4::jsonb)`, t.Tenant, t.Space, mission, events)
	if !t.dirty {
		t.exec("INSERT INTO ensemble.outbox(tenant,space,seq) VALUES ($1,$2,$3)", t.Tenant, t.Space, last)
		t.dirty = true
	}
}

func executionQuoteAllowed(m Mission, x Task, q Quote) bool {
	if m.ApplicationModel != nil && x.Role != "verifier" {
		want, err := m.ApplicationQuote(x.Role)
		return err == nil && want == q
	}
	if strings.HasPrefix(q.Provider, "application/") {
		return false
	}
	if m.ChoosingOnAccount() {
		return m.AcceptReaderQuote(x, q)
	}
	if m.Mode == Evaluation {
		want, err := m.CorpusQuote(x)
		return err == nil && want == q
	}
	if m.Corpus != nil || x.Pack != nil || x.Partition != nil {
		return false
	}
	if x.Role == "tool" {
		want, err := m.ToolQuote(x)
		return err == nil && want == q
	}
	if x.Tool != "" || strings.HasPrefix(q.Provider, "local/wasi-tool-") {
		return false
	}
	if m.LocalModel == "" {
		return true
	}
	if m.Mode != Local || m.LocalModel != DeviceModel || m.Publish || q.MaxCost != 0 {
		return false
	}
	if x.Role == "verifier" {
		return q.Provider == m.DeviceChecker() && q.Account == "" && q.Provider != ""
	}
	return q.Provider == "local/"+DeviceModel && q.Account == "local-device" && q.Concurrent > 0 && q.Concurrent <= 2
}

const workerMessagesSQL = `SELECT data FROM ensemble.messages
 WHERE tenant=$1 AND space=$2 AND mission=$3 AND message_revision=$4
 AND message_kind NOT IN ('question','answer') ORDER BY logged_at DESC,id LIMIT 32`
