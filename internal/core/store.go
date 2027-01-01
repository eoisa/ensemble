// Package core owns authorization, transaction boundaries and mission state.
// A Scope is derived from the authenticated identity, never from a model or a request body.
package core

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/eoisa/ensemble/internal/observed"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrDenied   = errors.New("operation outside current grant")
	ErrMissing  = errors.New("resource not found")
	ErrConflict = errors.New("stale revision or conflicting operation")
	ErrInvalid  = errors.New("invalid request")
	ErrLimit    = errors.New("capacity or budget exhausted")
	ErrStale    = errors.New("attempt no longer authorized")
	ErrIdle     = errors.New("no ready work")
	// A group of heartbeats or starts belongs entirely to a closed mission
	// generation. Never use this for receipts, whose late bills need settlement.
	ErrGroupStale = fmt.Errorf("group closed: %w", ErrStale)
)

func invalid(reason string) error { return fmt.Errorf("%w: %s", ErrInvalid, reason) }
func ID(prefix string) string     { return prefix + "_" + strings.ToLower(rand.Text()) }
func Digest(b []byte) string      { sum := sha256.Sum256(b); return hex.EncodeToString(sum[:]) }
func fingerprint(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return Digest(b)
}

var identifier = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,95}$")

func ValidID(id string) bool { return identifier.MatchString(id) }

type Scope struct {
	Tenant string `json:"tenant"`
	Space  string `json:"space"`
}

func (s Scope) Valid() bool { return ValidID(s.Tenant) && ValidID(s.Space) }

// Serialize replicas on a stable key before queuing on a frequently
// replaced workspace tuple. The two-integer advisory namespace is separate
// from the one-bigint migration lock. A collision can only delay a writer.
// The row lock, deployment pin and row policies remain authoritative.
func (s Scope) writerLane() (int32, int32) {
	key := sha256.Sum256([]byte("ensemble.writer\x00" + s.Tenant + "\x00" + s.Space))
	return int32(binary.BigEndian.Uint32(key[:4])), int32(binary.BigEndian.Uint32(key[4:8]))
}

// At most four new claims per workspace can queue on the cross-process
// writer lane. A busy process can then lend its connection to renewals.
// The negative bigint space is disjoint from both migration and writer
// locks. A collision delays claims and never grants authority.
func (s Scope) claimLane() int64 {
	key := sha256.Sum256([]byte("ensemble.claim\x00" + s.Tenant + "\x00" + s.Space))
	return (int64(binary.BigEndian.Uint64(key[:8])) | (-1 << 63)) &^ 3
}

type Principal struct {
	Scope
	User string `json:"user"`
}
type Member struct {
	Suspended bool   `json:"suspended,omitempty"`
	Revision  int    `json:"revision"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	Role      string `json:"role"`
	Disabled  bool   `json:"disabled"`
}

func (m Member) Admin() bool    { return m.Role == "admin" }
func (m Member) Security() bool { return m.Admin() || m.Role == "security" }

type Workspace struct {
	Frozen      bool   `json:"frozen"`
	Revision    int    `json:"revision"`
	ID          string `json:"id"`
	Name        string `json:"name"`
	Budget      int64  `json:"budget"`
	Spent       int64  `json:"spent"`
	Held        int64  `json:"held"`
	MaxWorkers  int    `json:"maxWorkers"`
	AllowLarge  bool   `json:"allowLarge"`
	SinglePilot bool   `json:"singlePilot,omitempty"`
}
type Event struct {
	Seq        int64       `json:"seq"`
	Mission    string      `json:"mission,omitempty"`
	Actor      string      `json:"actor"`
	Kind       string      `json:"kind"`
	Detail     string      `json:"detail"`
	At         time.Time   `json:"at"`
	Private    bool        `json:"private,omitempty"`
	Subject    string      `json:"subject,omitempty"`
	Inspection *Inspection `json:"inspection,omitempty"`
}
type Store struct {
	process   ProcessRole
	instance  string
	poolTag   string
	textMode  int
	stopHints bool
	writers   *writers
	pins      map[Scope]configPin
	Pool      *pgxpool.Pool
	Wake      func(Scope)
}

func Open(ctx context.Context, url string) (*Store, error) {
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	config.ConnConfig.RuntimeParams["statement_timeout"] = "15000"
	config.ConnConfig.RuntimeParams["idle_in_transaction_session_timeout"] = "15000"
	config.ConnConfig.RuntimeParams["application_name"] = "ensemble"
	config.AfterConnect = checkConnection
	p, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, err
	}
	if err := verifyBoundaries(ctx, p); err != nil {
		p.Close()
		return nil, err
	}
	// The built-in Unicode collation has different names across
	// PostgreSQL versions. Resolve a fixed SQL choice once per pool.
	var mode int
	err = p.QueryRow(ctx, `SELECT coalesce(max(CASE collname WHEN 'unicode' THEN 3 WHEN 'pg_unicode_fast' THEN 2 WHEN 'pg_c_utf8' THEN 1 ELSE 0 END),0)
 FROM pg_catalog.pg_collation WHERE collnamespace='pg_catalog'::regnamespace
   AND collencoding IN (-1,pg_char_to_encoding('UTF8')) AND collname IN ('unicode','pg_unicode_fast','pg_c_utf8')`).Scan(&mode)
	if err != nil {
		p.Close()
		return nil, err
	}
	var tag string
	var process ProcessRole
	// A restricted service may lack access to lock metadata. Keep its
	// existing committed-state watcher without requiring extra privileges.
	var hints bool
	err = p.QueryRow(ctx, `SELECT CASE WHEN session_user='ensemble_runtime' THEN 'shared'
      ELSE coalesce((SELECT pool_tag::text FROM ensemble.pool_logins WHERE principal=session_user),'') END,
    coalesce((SELECT process_role FROM ensemble.pool_logins WHERE principal=session_user),''),
    pg_catalog.has_table_privilege('pg_catalog.pg_locks','SELECT')
    AND pg_catalog.has_table_privilege('pg_catalog.pg_database','SELECT')
    AND pg_catalog.has_function_privilege('pg_catalog.pg_lock_status()','EXECUTE')
    AND pg_catalog.has_function_privilege('pg_catalog.pg_try_advisory_xact_lock_shared(bigint)','EXECUTE')`).Scan(&tag, &process, &hints)
	if err != nil || tag == "" {
		p.Close()
		if err != nil {
			return nil, err
		}
		return nil, ErrPoolLogin
	}
	return &Store{process: process, Pool: p, writers: &writers{}, textMode: mode, instance: ID("process"), poolTag: tag, stopHints: hints}, nil
}

// Tx keeps the first database failure. All writes including pending receipts
// roll back together. No external calls may be made inside a transaction.
type Tx struct {
	process  ProcessRole
	executor string
	poolTag  string
	textMode int
	ctx      context.Context
	db       pgx.Tx
	Scope
	Actor     Member
	Workspace Workspace
	Now       time.Time
	clock     observed.Sample
	failure   error
	dirty     bool
	binding   string
	prices    map[string]Quote
}

func (t *Tx) fail(err error) {
	if err != nil && t.failure == nil {
		t.failure = err
	}
}
func (t *Tx) exec(q string, args ...any) {
	if t.failure == nil {
		_, err := t.db.Exec(t.ctx, q, args...)
		t.fail(err)
	}
}
func (t *Tx) read(q string, dest any, args ...any) bool {
	if t.failure != nil {
		return false
	}
	err := t.db.QueryRow(t.ctx, q, args...).Scan(dest)
	if errors.Is(err, pgx.ErrNoRows) {
		return false
	}
	t.fail(err)
	return err == nil
}
func list[T any](t *Tx, q string, args ...any) []T {
	out := []T{}
	if t.failure != nil {
		return out
	}
	rows, err := t.db.Query(t.ctx, q, args...)
	if err != nil {
		t.fail(err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var v T
		if err = rows.Scan(&v); err != nil {
			t.fail(err)
			break
		}
		out = append(out, v)
	}
	t.fail(rows.Err())
	return out
}

// Bind the entire primary key even with RLS. A generic plan first costed
// for a tiny workspace can otherwise scan every row in the next workspace.
// Table names are fixed service constants. Row security stays in force.
func lookup(table string) string {
	if table == "tasks" {
		table = "live_tasks"
	}
	return "SELECT data FROM ensemble." + table + " WHERE tenant=$2 AND space=$3 AND id=$1"
}
func (t *Tx) get(table, id string, dest any) bool {
	return t.read(lookup(table), dest, id, t.Tenant, t.Space)
}
func (t *Tx) save(table, id string, v any, mission ...string) {
	cols, vals := "", ""
	args := []any{t.Tenant, t.Space, id, v}
	if len(mission) == 1 {
		cols = ",mission"
		vals = ",$5"
		args = append(args, mission[0])
	}
	tail := " ON CONFLICT(tenant,space,id) DO UPDATE SET data=excluded.data"
	switch table {
	case "messages", "artifacts", "snapshots", "exposures":
		tail = ""
	}
	t.exec("INSERT INTO ensemble."+table+"(tenant,space,id,data"+cols+") VALUES ($1,$2,$3,$4"+vals+")"+tail, args...)
}
func (t *Tx) Event(mission, kind, detail string) {
	t.record(Event{Mission: mission, Kind: kind, Detail: detail})
}
func (t *Tx) record(e Event) {
	if e.Actor == "" {
		e.Actor = t.Actor.ID
	}
	e.At = t.Now
	t.read("UPDATE ensemble.workspaces SET cursor=cursor+1,public_cursor=public_cursor+($1::boolean::int) RETURNING cursor", &e.Seq, !e.Private)
	t.exec("INSERT INTO ensemble.events(tenant,space,seq,mission,data) VALUES ($1,$2,$3,$4,$5)", t.Tenant, t.Space, e.Seq, e.Mission, e)
	// Coalesce a transaction into one work notification. Private forum
	// activity, session events and informational chat cannot wake a model.
	if e.Mission != "" && !e.Private && !t.dirty && e.Kind != "evaluation.progress" && !strings.HasPrefix(e.Kind, "conversation.") && !strings.HasPrefix(e.Kind, "forum.") {
		t.exec("INSERT INTO ensemble.outbox(tenant,space,seq) VALUES ($1,$2,$3)", t.Tenant, t.Space, e.Seq)
		t.dirty = true
	}
}
func (t *Tx) Events(mission string, after int64, limit int) []Event {
	// Apply the original private sequence cutoff before projecting an
	// audience-specific sequence. A private event must never shift the check.
	const visible = `WITH visible AS (
    SELECT e.seq,CASE WHEN e.seq<=coalesce((m.data->>'withheldSeq')::bigint,0)
       THEN (e.data-'subject') || '{"detail":"Withheld"}'::jsonb ELSE e.data END AS data
    FROM ensemble.events e LEFT JOIN ensemble.missions m ON m.id=e.mission
    WHERE ($2='' OR e.mission=$2)`
	if t.Actor.Admin() {
		return list[Event](t, visible+` AND e.seq>$1) SELECT data FROM visible ORDER BY seq LIMIT $3`, after, mission, limit)
	}
	// Renumber the projection so even a sequence gap cannot reveal a hidden discussion.
	return list[Event](t, visible+` AND (NOT (e.data ? 'private') OR ($3 AND e.data->>'actor'=$4))
   ), numbered AS (SELECT data,row_number() OVER (ORDER BY seq) AS ordinal FROM visible)
   SELECT jsonb_set(data,'{seq}',to_jsonb(ordinal)) FROM numbered WHERE ordinal>$1 ORDER BY ordinal LIMIT $5`,
		after, mission, t.Actor.Security(), t.Actor.ID, limit)
}
func (t *Tx) Head() int64 {
	var n int64
	t.read("SELECT CASE WHEN $1 THEN cursor ELSE public_cursor+forum_cursor+coalesce((SELECT forum_cursor FROM ensemble.members WHERE id=$2),0) END FROM ensemble.workspaces", &n, t.Actor.Admin(), t.Actor.ID)
	return n
}
func (t *Tx) Members() []Member {
	return list[Member](t, "SELECT data FROM ensemble.members WHERE (data->>'disabled')='false' AND ($1 OR coalesce(data->>'suspended','false')='false') ORDER BY id", t.Actor.Admin())
}
func (m Member) enabledFor(id string) bool { return m.ID == id && !m.Disabled && !m.Suspended }

func (t *Tx) member(id string) (Member, bool) {
	var m Member
	ok := t.get("members", id, &m)
	return m, ok && m.enabledFor(id)
}

func (s *Store) executorFor(scope Scope) string {
	if s.instance == "" {
		return ""
	}
	// Never expose the same identifier to two workspaces on a shared host.
	return "executor_" + fingerprint([]string{s.instance, scope.Tenant, scope.Space})[:32]
}

type txMode uint8

const (
	txRead txMode = iota
	txSetup
	txWorker
	txMatrixRenew
	txMatrixStart
	txReturn
	txClaim
	txCommand
	txIntervention
)

// The same database locks protect both zero-cost matrix check-ins. A
// preflight has not started an operation, so ordinary worker queueing applies.
func (m txMode) sharedClock() bool { return m == txMatrixRenew || m == txMatrixStart }

const guardSchema = "SELECT pg_advisory_xact_lock_shared(5830101)"
const setScope = "SELECT set_config('ensemble.tenant',$1,true),set_config('ensemble.space',$2,true)"
const currentClock = "SELECT clock_timestamp()"

// A view always uses one read-only repeatable-read transaction. Send
// the same ordered statements together. The server establishes the
// tenant context in a separate statement before either RLS lookup.
// Only transaction setup is pipelined. No mission data is requested
// before authorization.
func (t *Tx) viewIdentity(user, query string, args []any) (workspace, member bool, err error) {
	b := &pgx.Batch{}
	b.Queue(guardSchema)
	b.Queue(setScope, t.Tenant, t.Space)
	scan := func(dst any, present *bool) func(pgx.Row) error {
		return func(row pgx.Row) error {
			if e := row.Scan(dst); e != nil {
				if errors.Is(e, pgx.ErrNoRows) {
					return nil
				}
				return e
			}
			*present = true
			return nil
		}
	}
	b.Queue(query, args...).QueryRow(scan(&t.Workspace, &workspace))
	if user != "" {
		b.Queue(lookup("members"), user, t.Tenant, t.Space).QueryRow(scan(&t.Actor, &member))
	}
	b.Queue(currentClock).QueryRow(func(row pgx.Row) error { return row.Scan(&t.Now) })
	sent := time.Now()
	err = t.db.SendBatch(t.ctx, b).Close()
	t.clock = observed.Bracket(sent, time.Now(), t.Now)
	return
}

func (s *Store) run(ctx context.Context, p Principal, mode txMode, fn func(*Tx) error) error {
	// A split pool is only usable for the binding read until the
	// deployment version and the database role have both been checked.
	if s.process != Combined && s.pins == nil && (mode != txRead || p.User != "") {
		return ErrDenied
	}
	if p.User != "" && s.process != Combined && s.process != APIProcess {
		return ErrDenied
	}
	write, setup := mode != txRead, mode == txSetup
	if !p.Scope.Valid() {
		return ErrDenied
	}
	opts := pgx.TxOptions{}
	if !write {
		opts.AccessMode = pgx.ReadOnly
		opts.IsoLevel = pgx.RepeatableRead
	}
	t := &Tx{process: s.process, ctx: ctx, Scope: p.Scope, textMode: s.textMode, poolTag: s.poolTag}
	t.executor = s.executorFor(p.Scope)
	txFunc := func(db pgx.Tx) error {
		t.db = db
		q := "SELECT data FROM ensemble.workspaces"
		var args []any
		if s.pins != nil {
			pin, ok := s.pins[p.Scope]
			if !ok || setup {
				return ErrDenied
			}
			q += " WHERE config_version=$1 AND config_digest=$2 AND incarnation=$3 AND NOT recovery_pending"
			args = []any{pin.Version, pin.Digest, pin.Incarnation}
			t.binding = pin.Binding
			t.prices = pin.Prices
		}
		var ok, active bool
		if write {
			t.exec(guardSchema)
			if mode == txClaim {
				var granted bool
				t.read(claimRoom, &granted, p.Scope.claimLane())
				if t.failure != nil {
					return t.failure
				}
				if !granted {
					return errAdmissionBusy
				}
			}
			a, b := p.Scope.writerLane()
			// Existing free matrix clocks and acknowledgment-only writes may overlap.
			// A grant, pause, recovery or any other writer still takes
			// the same exclusive lock before reading workspace state.
			lock := ",pg_advisory_xact_lock($3::int,$4::int)"
			if mode.sharedClock() || mode == txReturn {
				lock = ",pg_advisory_xact_lock_shared($3::int,$4::int)"
				// Protect the binding while allowing a progress event to
				// increment the workspace cursor without a lock upgrade.
				q += " FOR KEY SHARE"
			} else {
				q += " FOR UPDATE"
			}
			t.exec(setScope+lock, p.Tenant, p.Space, a, b)
			ok = t.read(q, &t.Workspace, args...)
			if t.failure != nil {
				return t.failure
			}
		} else {
			var err error
			ok, active, err = t.viewIdentity(p.User, q, args)
			if err != nil {
				return err
			}
			active = active && t.Actor.enabledFor(p.User)
		}
		if !setup && !ok {
			if s.pins != nil {
				return ErrConfiguration
			}
			return ErrDenied
		}
		if p.User == "" {
			t.Actor = Member{ID: "ensemble-system", Role: "system"}
		} else {
			if write {
				t.Actor, active = t.member(p.User)
			}
			if t.failure != nil {
				return t.failure
			}
			if !active {
				return ErrDenied
			}
		}
		if write {
			sent := time.Now()
			t.read(currentClock, &t.Now)
			t.clock = observed.Bracket(sent, time.Now(), t.Now)
		}
		before := t.Workspace
		err := fn(t)
		if t.failure != nil {
			return t.failure
		}
		if err != nil {
			return err
		}
		if t.Workspace != before && !setup {
			if mode.sharedClock() || mode == txReturn {
				return ErrDenied
			}
			t.exec("UPDATE ensemble.workspaces SET data=$1", t.Workspace)
		}
		return t.failure
	}
	run := func() error {
		if write {
			if err := s.writers.enter(ctx, p.Scope, mode); err != nil {
				return err
			}
			defer s.writers.leave(p.Scope)
		}
		return pgx.BeginTxFunc(ctx, s.Pool, opts, txFunc)
	}
	err := run()
	if err == nil && t.dirty && s.Wake != nil {
		s.Wake(p.Scope)
	}
	return err
}
func (s *Store) View(ctx context.Context, p Principal, fn func(*Tx) error) error {
	if p.User == "" {
		return ErrDenied
	}
	return s.run(ctx, p, txRead, fn)
}
func (s *Store) Write(ctx context.Context, p Principal, fn func(*Tx) error) error {
	if p.User == "" {
		return ErrDenied
	}
	return s.run(ctx, p, txCommand, fn)
}

// Intervene has the permissions of Write. It changes only local writer
// scheduling. A stop cannot preempt a transaction already in progress.
func (s *Store) Intervene(ctx context.Context, p Principal, fn func(*Tx) error) error {
	if p.User == "" {
		return ErrDenied
	}
	return s.run(ctx, p, txIntervention, fn)
}

func (s *Store) system(ctx context.Context, scope Scope, fn func(*Tx) error) error {
	return s.run(ctx, Principal{Scope: scope}, txWorker, fn)
}
func (s *Store) Provision(ctx context.Context, scope Scope, w Workspace, members []Member) error {
	if w.ID != scope.Space || w.Budget <= 0 || w.MaxWorkers < 1 || w.Spent != 0 || w.Held != 0 {
		return ErrInvalid
	}
	return s.run(ctx, Principal{Scope: scope}, txSetup, func(t *Tx) error {
		t.exec("INSERT INTO ensemble.workspaces(tenant,space,data) VALUES($1,$2,$3) ON CONFLICT DO NOTHING", scope.Tenant, scope.Space, w)
		for _, m := range members {
			if !ValidID(m.ID) || m.ID == "ensemble-system" || !(m.Admin() || m.Role == "member" || m.Role == "security" || m.Role == "service") {
				return ErrInvalid
			}
			t.exec("INSERT INTO ensemble.members(tenant,space,id,data) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING", scope.Tenant, scope.Space, m.ID, m)
		}
		return nil
	})
}

// Command returns an opaque reference only. Replayed responses must never
// contain a cached private body after the viewer has lost access.
type Receipt struct {
	ID    string `json:"id"`
	State string `json:"state,omitempty"`
	// Opaque launch commitment only. Never cache the owner's text,
	// choice list, model replies or approved programs in a command receipt.
	OfferDigest string `json:"offerDigest,omitempty"`
}

func (t *Tx) Command(key, operation string, payload any, fn func() (Receipt, error)) (Receipt, error) {
	var r Receipt
	if !ValidID(key) {
		return r, invalid("supply a unique Idempotency-Key")
	}
	// A partially decoded request can contain missing required values with
	// no canonical representation. Reject it before consulting retry state.
	raw, encodeErr := json.Marshal([]any{operation, payload})
	if encodeErr != nil {
		return r, ErrInvalid
	}
	digest := Digest(raw)
	var prev string
	if t.read("SELECT digest FROM ensemble.receipts WHERE actor=$1 AND key=$2", &prev, t.Actor.ID, key) {
		if prev != digest {
			return r, ErrConflict
		}
		t.read("SELECT result FROM ensemble.receipts WHERE actor=$1 AND key=$2", &r, t.Actor.ID, key)
		return r, t.failure
	}
	if t.failure != nil {
		return r, t.failure
	}
	r, err := fn()
	if err != nil {
		return r, err
	}
	t.exec("INSERT INTO ensemble.receipts(tenant,space,actor,key,digest,result) VALUES($1,$2,$3,$4,$5,$6)", t.Tenant, t.Space, t.Actor.ID, key, digest, r)
	return r, t.failure
}

func (t *Tx) Denial(operation string) {
	t.record(Event{Kind: "access.denied", Detail: operation, Private: true})
}
