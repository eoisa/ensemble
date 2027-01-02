package core

import (
	"context"
	"errors"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
)

var ErrPoolLogin = errors.New("database login is not assigned to this deployed workspace")
var poolName = regexp.MustCompile("^ensemble_pool_[a-z][a-z0-9_]{0,48}$")

// ValidPoolLogin identifies the reserved syntax for a dedicated login.
// It says nothing about whether an actual role is authorized.
func ValidPoolLogin(login string) bool { return poolName.MatchString(login) }

// PoolLogin is an operator receipt. It never contains an authentication
// secret. Database administrators provision and retire actual credentials.
type PoolLogin struct {
	ProcessRole     ProcessRole `json:"processRole,omitempty"`
	PoolTag         string      `json:"poolTag"`
	Login           string      `json:"login"`
	Tenant          string      `json:"tenant"`
	Space           string      `json:"space"`
	Version         int64       `json:"version"`
	Approval        string      `json:"approval"`
	At              time.Time   `json:"approvedAt"`
	ApprovedBy      string      `json:"approvedBy"`
	RetiredAt       *time.Time  `json:"retiredAt,omitempty"`
	RetiredBy       *string     `json:"retiredBy,omitempty"`
	Retirement      *string     `json:"retirement,omitempty"`
	IdentityMatches bool        `json:"identityMatches"`
}

// Scope access is a grant to an existing, dedicated login. Both it and
// the parent runtime role must be unprivileged. No membership to switch
// roles, pass on privileges or acquire additional group rights is needed.
const poolRoleOK = `SELECT r.oid FROM pg_catalog.pg_roles r
 JOIN pg_catalog.pg_auth_members m ON m.member=r.oid
 JOIN pg_catalog.pg_roles g ON g.oid=m.roleid AND g.rolname='ensemble_runtime'
 WHERE r.rolname=$1 AND r.rolcanlogin AND r.rolinherit
 AND NOT (r.rolsuper OR r.rolcreatedb OR r.rolcreaterole OR r.rolreplication OR r.rolbypassrls)
 AND NOT (g.rolsuper OR g.rolcreatedb OR g.rolcreaterole OR g.rolreplication OR g.rolbypassrls)
 AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_auth_members x WHERE x.member=g.oid OR
    (x.member=r.oid AND (x.roleid<>g.oid OR NOT x.inherit_option OR x.admin_option OR x.set_option)))
 AND NOT has_schema_privilege(r.oid,'ensemble','CREATE')
 AND NOT has_table_privilege(r.oid,'ensemble.pool_logins','INSERT,UPDATE,DELETE,TRUNCATE,TRIGGER')
 AND NOT has_any_column_privilege(r.oid,'ensemble.pool_logins','INSERT,UPDATE')
 AND NOT EXISTS(SELECT 1 FROM pg_catalog.pg_class WHERE relnamespace='ensemble'::regnamespace AND relowner=r.oid)
 AND NOT EXISTS(SELECT 1 FROM pg_catalog.pg_database WHERE datname=current_database() AND datdba=r.oid)`

// PoolAccess is an offline operation on the database owner connection.
// An approval validates and locks the same policy the process must bind.
// A revocation does not require the old login, config file or role to exist.
func PoolAccess(ctx context.Context, admin, action, login, ref string, d *Deployment) (PoolLogin, error) {
	var receipt PoolLogin
	if admin == "" || !poolName.MatchString(login) || (action != "show" && !ValidID(ref)) ||
		(action == "show" && ref != "") || action != "allow" && action != "revoke" && action != "show" {
		return receipt, ErrInvalid
	}
	if action == "allow" && (d == nil || !d.Scope.Valid() || len(d.Digest) != 64) {
		return receipt, ErrInvalid
	}
	role := Combined
	if action == "allow" && d.ProcessLogins != nil {
		var err error
		role, err = d.ProcessLogins.Role(login)
		if err != nil {
			return receipt, err
		}
	}
	conn, err := pgx.Connect(ctx, admin)
	if err != nil {
		return receipt, err
	}
	defer conn.Close(ctx)
	err = pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL search_path=pg_catalog,pg_temp"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock_shared(5830101)"); err != nil {
			return err
		}
		var owner bool
		if err := tx.QueryRow(ctx, `SELECT current_user=session_user AND pg_get_userbyid(relowner)=session_user
        FROM pg_class WHERE oid='ensemble.pool_logins'::regclass`).Scan(&owner); err != nil {
			return err
		}
		if !owner {
			return ErrDenied
		}
		if action == "allow" {
			var oid uint32
			if err := tx.QueryRow(ctx, poolRoleOK, login).Scan(&oid); errors.Is(err, pgx.ErrNoRows) {
				return ErrPoolLogin
			} else if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, "SELECT set_config('ensemble.tenant',$1,true),set_config('ensemble.space',$2,true)", d.Tenant, d.Space); err != nil {
				return err
			}
			// Lock the workspace before any registry row, as in sync.
			var version int64
			var incarnation string
			err := tx.QueryRow(ctx, `SELECT config_version,incarnation FROM ensemble.workspaces
           WHERE tenant=$1 AND space=$2 AND config_digest=$3 AND config_version>0 AND NOT recovery_pending
           FOR UPDATE`, d.Tenant, d.Space, d.Digest).Scan(&version, &incarnation)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrConfiguration
			}
			if err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, `INSERT INTO ensemble.pool_logins(principal,principal_oid,database_oid,
           tenant,space,version,digest,incarnation,approval,process_role) VALUES ($1,$2,
           (SELECT oid FROM pg_database WHERE datname=current_database()),$3,$4,$5,$6,$7,$8,$9)
           ON CONFLICT (principal) DO NOTHING`, login, oid, d.Tenant, d.Space, version, d.Digest, incarnation, ref, role); err != nil {
				return err
			}
		}
		if action == "revoke" {
			if _, err := tx.Exec(ctx, `UPDATE ensemble.pool_logins SET retirement=$2,retired_at=clock_timestamp(),retired_by=session_user
           WHERE principal=$1 AND retired_at IS NULL`, login, ref); err != nil {
				return err
			}
		}
		err := tx.QueryRow(ctx, `SELECT process_role,pool_tag::text,principal,tenant,space,version,approval,approved_at,approved_by,
          retired_at,retired_by,retirement,
          EXISTS(SELECT 1 FROM pg_roles WHERE oid=principal_oid AND rolname=principal)
          AND EXISTS(SELECT 1 FROM pg_database WHERE oid=database_oid AND datname=current_database())
          FROM ensemble.pool_logins WHERE principal=$1`, login).Scan(&receipt.ProcessRole, &receipt.PoolTag, &receipt.Login, &receipt.Tenant, &receipt.Space,
			&receipt.Version, &receipt.Approval, &receipt.At, &receipt.ApprovedBy, &receipt.RetiredAt, &receipt.RetiredBy,
			&receipt.Retirement, &receipt.IdentityMatches)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrMissing
		}
		if err != nil {
			return err
		}
		if action == "allow" && (receipt.RetiredAt != nil || !receipt.IdentityMatches || receipt.Approval != ref ||
			receipt.Tenant != d.Tenant || receipt.Space != d.Space || receipt.ProcessRole != role) {
			return ErrConflict
		}
		if action == "revoke" && (receipt.Retirement == nil || *receipt.Retirement != ref) {
			return ErrConflict
		}
		return nil
	})
	if err != nil {
		return PoolLogin{}, err
	}
	return receipt, nil
}

// Check the physical login rather than a role selected after connection.
// Run for every new connection. Live per-row restrictions remain in force
// on a previously admitted connection, including after retirement.
func checkConnection(ctx context.Context, c *pgx.Conn) error {
	var login string
	var safe bool
	err := c.QueryRow(ctx, `SELECT session_user, current_user=session_user AND NOT
  (rolsuper OR rolbypassrls OR rolcreaterole OR rolcreatedb OR rolreplication)
  AND row_security_active('ensemble.workspaces'::regclass)
  FROM pg_catalog.pg_roles WHERE rolname=session_user`).Scan(&login, &safe)
	if err != nil {
		return err
	}
	if !safe {
		return errors.New("the runtime database role must be subject to row security and have no administrative privileges")
	}
	if login == "ensemble_runtime" {
		return nil
	}
	if !poolName.MatchString(login) {
		return ErrPoolLogin
	}
	var ok bool
	err = c.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM ensemble.pool_logins WHERE principal=session_user
     AND principal_oid IN (`+poolRoleOK+`))`, login).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return ErrPoolLogin
	}
	return nil
}

// CheckPool refuses a broad login when a dedicated process was requested.
// Also refuse accidental use of the maintenance commands from a pool.
func (s *Store) CheckPool(ctx context.Context, expected string, deployments []Deployment, serving bool) error {
	var actual string
	if err := s.Pool.QueryRow(ctx, "SELECT session_user").Scan(&actual); err != nil {
		return err
	}
	role := Combined
	if serving {
		for _, d := range deployments {
			if d.ProcessLogins != nil {
				selected, err := d.ProcessLogins.Role(expected)
				role = selected
				if err != nil {
					return err
				}
			}
		}
	}
	if expected == "" && actual == "ensemble_runtime" {
		return nil
	}
	if !serving || len(deployments) != 1 || !poolName.MatchString(expected) || expected != actual {
		return ErrPoolLogin
	}
	d := deployments[0]
	var ok bool
	err := s.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM ensemble.pool_logins
    WHERE principal=session_user AND tenant=$1 AND space=$2 AND digest=$3 AND process_role=$4)`, d.Tenant, d.Space, d.Digest, role).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return ErrPoolLogin
	}
	return nil
}

// Check structural coverage during migration and process startup. A new
// application table cannot silently rely on only the request boundary.
// This detects missing policies, not arbitrary tampering by a DBA.
func verifyBoundaries(ctx context.Context, db interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}) error {
	var ok bool
	err := db.QueryRow(ctx, `SELECT
   EXISTS(SELECT 1 FROM pg_catalog.pg_class WHERE oid='ensemble.pool_logins'::regclass
      AND relrowsecurity AND NOT pg_catalog.has_table_privilege('ensemble_runtime',oid,'INSERT,UPDATE,DELETE,TRUNCATE,TRIGGER'))
   AND NOT pg_catalog.has_any_column_privilege('ensemble_runtime','ensemble.pool_logins','INSERT,UPDATE')
   AND EXISTS(SELECT 1 FROM pg_catalog.pg_trigger tr JOIN pg_catalog.pg_proc f ON tr.tgfoid=f.oid
     WHERE tr.tgrelid='ensemble.effects'::regclass AND tr.tgname='guard_owner_receipt'
     AND tr.tgenabled IN ('A','O') AND f.oid='ensemble.guard_owner_receipt()'::regprocedure
     AND NOT f.prosecdef AND f.proconfig @> ARRAY['search_path=pg_catalog, pg_temp']
     AND NOT pg_catalog.has_function_privilege('ensemble_runtime',f.oid,'EXECUTE'))
   AND EXISTS(SELECT 1 FROM pg_catalog.pg_trigger tr JOIN pg_catalog.pg_proc f ON tr.tgfoid=f.oid
     WHERE tr.tgrelid='ensemble.incidents'::regclass AND tr.tgname='sync_incident_blocks'
     AND tr.tgenabled IN ('A','O') AND tr.tgtype=21 AND f.oid='ensemble.sync_incident_blocks()'::regprocedure
     AND NOT f.prosecdef AND f.proconfig @> ARRAY['search_path=pg_catalog']
     AND NOT pg_catalog.has_function_privilege('ensemble_runtime',f.oid,'EXECUTE'))
   AND NOT pg_catalog.has_table_privilege('ensemble_runtime','ensemble.incident_blocks','DELETE,TRUNCATE,TRIGGER')
   AND NOT pg_catalog.has_column_privilege('ensemble_runtime','ensemble.incident_blocks','ticket','UPDATE')
   AND NOT pg_catalog.has_table_privilege('ensemble_runtime','ensemble.forum_samples','DELETE,TRUNCATE,TRIGGER')
   AND (SELECT count(*)=9 AND bool_and(
          pg_catalog.has_column_privilege('ensemble_runtime',a.attrelid,a.attnum,'SELECT')
          AND pg_catalog.has_column_privilege('ensemble_runtime',a.attrelid,a.attnum,'UPDATE')
              = (a.attname IN ('decision','finished_at'))
          AND pg_catalog.has_column_privilege('ensemble_runtime',a.attrelid,a.attnum,'INSERT')
              = (a.attname IN ('tenant','space','id','reviewer','source','attempt','drawn_at')))
        FROM pg_catalog.pg_attribute a
        WHERE a.attrelid='ensemble.forum_samples'::regclass AND a.attnum>0 AND NOT a.attisdropped)
   AND NOT pg_catalog.has_table_privilege('ensemble_runtime','ensemble.forum_positions','DELETE,TRUNCATE,TRIGGER')
   AND (SELECT count(*)=4 AND bool_and(
          pg_catalog.has_column_privilege('ensemble_runtime',a.attrelid,a.attnum,'SELECT')
          AND pg_catalog.has_column_privilege('ensemble_runtime',a.attrelid,a.attnum,'INSERT')
          AND pg_catalog.has_column_privilege('ensemble_runtime',a.attrelid,a.attnum,'UPDATE') = (a.attname='edge'))
        FROM pg_catalog.pg_attribute a
        WHERE a.attrelid='ensemble.forum_positions'::regclass AND a.attnum>0 AND NOT a.attisdropped)
   AND (SELECT count(*)=16 FROM pg_catalog.pg_policy p JOIN (VALUES
      ('ensemble.forum_positions'::regclass,'api_process','*'),
      ('ensemble.forum_samples'::regclass,'api_process','*'),('ensemble.forum_samples'::regclass,'open_review','w'),
      ('ensemble.reviews'::regclass,'api_process','*'),('ensemble.releases'::regclass,'api_process','*'),
      ('ensemble.receipts'::regclass,'api_process','*'),('ensemble.events'::regclass,'public_events','r'),
      ('ensemble.threads'::regclass,'visible_thread','*'),('ensemble.posts'::regclass,'visible_post','*'),
      ('ensemble.post_links'::regclass,'visible_link','*'),('ensemble.objections'::regclass,'visible_challenge','*'),
      ('ensemble.incidents'::regclass,'case_read','r'),('ensemble.incidents'::regclass,'case_update','w'),
      ('ensemble.incidents'::regclass,'case_insert','a'),('ensemble.incident_blocks'::regclass,'mirror_insert','a'),
      ('ensemble.incident_blocks'::regclass,'mirror_update','w')
    ) expected(target,guard,kind) ON p.polrelid=target AND p.polname=guard AND p.polcmd::text=kind
    WHERE NOT p.polpermissive AND 'ensemble_runtime'::regrole::oid=ANY(p.polroles)
     AND CASE WHEN kind='a' OR guard='mirror_update' THEN p.polwithcheck IS NOT NULL ELSE p.polqual IS NOT NULL END)
   AND (SELECT count(*)=10 FROM pg_catalog.pg_policy p JOIN (VALUES
      ('ensemble.workflows'::regclass,'api_process','*'),('ensemble.workflow_slots'::regclass,'api_insert','a'),
      ('ensemble.workflow_slots'::regclass,'api_update','w'),
      ('ensemble.sessions'::regclass,'api_process','*'),('ensemble.terminals'::regclass,'api_process','*'),
      ('ensemble.login_challenges'::regclass,'api_process','*'),
      ('ensemble.effects'::regclass,'release_insert','a'),('ensemble.effects'::regclass,'release_update','w'),
      ('ensemble.worker_checkins'::regclass,'checkin_process_insert','a'),
      ('ensemble.worker_checkins'::regclass,'checkin_process_update','w')
    ) expected(target,guard,kind) ON p.polrelid=target AND p.polname=guard AND p.polcmd::text=kind
    WHERE NOT p.polpermissive AND 'ensemble_runtime'::regrole::oid=ANY(p.polroles)
     AND CASE WHEN kind='*' OR guard='api_update' THEN p.polqual IS NOT NULL ELSE p.polwithcheck IS NOT NULL END)
   AND EXISTS(SELECT 1 FROM pg_catalog.pg_class c WHERE c.oid='ensemble.retired_ids'::regclass
      AND c.relrowsecurity AND NOT c.relforcerowsecurity
      AND NOT pg_catalog.has_table_privilege('ensemble_runtime',c.oid,'DELETE,TRUNCATE,TRIGGER')
      AND NOT pg_catalog.has_any_column_privilege('ensemble_runtime',c.oid,'SELECT,INSERT,UPDATE,REFERENCES')
      AND NOT EXISTS(SELECT FROM pg_catalog.pg_policy p WHERE p.polrelid=c.oid))
   AND EXISTS(SELECT 1 FROM pg_catalog.pg_proc p WHERE oid='ensemble.reject_retired()'::regprocedure
      AND p.prosecdef AND p.proconfig @> ARRAY['search_path=pg_catalog, pg_temp']
      AND NOT pg_catalog.has_function_privilege('ensemble_runtime',p.oid,'EXECUTE'))
   AND (SELECT count(*)=4 FROM pg_catalog.pg_trigger WHERE tgrelid IN
      ('ensemble.workspaces'::regclass,'ensemble.pool_logins'::regclass,'ensemble.provider_keys'::regclass,'ensemble.provider_accounts'::regclass)
      AND tgname='reject_retired' AND tgenabled IN ('O','A')
      AND tgfoid='ensemble.reject_retired()'::regprocedure AND tgtype=23)
   AND EXISTS(SELECT 1 FROM pg_catalog.pg_class WHERE oid='ensemble.live_tasks'::regclass
      AND relkind='v' AND reloptions @> ARRAY['security_invoker=true']
      AND NOT pg_catalog.has_table_privilege('ensemble_runtime',oid,'INSERT,UPDATE,DELETE'))
   -- tgtype 23 is a per-row BEFORE INSERT OR UPDATE trigger.
   AND EXISTS(SELECT 1 FROM pg_catalog.pg_trigger WHERE tgrelid='ensemble.recalled_work'::regclass
      AND tgname='keep_first_return' AND tgenabled IN ('O','A')
      AND tgfoid='ensemble.keep_first_return()'::regprocedure AND tgtype=23)
   AND NOT EXISTS(SELECT 1 FROM pg_catalog.pg_class WHERE oid IN ('ensemble.recalls'::regclass,'ensemble.recall_pages'::regclass)
      AND pg_catalog.has_any_column_privilege('ensemble_runtime',oid,'UPDATE'))
   AND NOT pg_catalog.has_column_privilege('ensemble_runtime','ensemble.recalled_work','attempt','UPDATE')
   AND (SELECT count(*)=6 AND bool_and(NOT p.prosecdef AND (p.proconfig @> ARRAY['search_path=pg_catalog']) IS TRUE)
      FROM pg_catalog.pg_proc p WHERE p.oid IN ('ensemble.task_lease_change()'::regprocedure,
       'ensemble.task_clock(text,text,text,text,text,integer)'::regprocedure,
       'ensemble.fence_work(text,text,text,integer,boolean)'::regprocedure,
       'ensemble.capture_recall(text,text,text,integer)'::regprocedure,'ensemble.keep_first_return()'::regprocedure,
       'ensemble.record_model_starts(text,text,text[],timestamptz)'::regprocedure))
   AND (SELECT count(*)=2 FROM pg_catalog.pg_trigger WHERE tgrelid='ensemble.tasks'::regclass
      AND tgname IN ('task_lease_insert','task_lease_update') AND tgenabled IN ('O','A')
      AND tgfoid='ensemble.task_lease_change()'::regprocedure)
   AND EXISTS(SELECT 1 FROM pg_catalog.pg_policy p WHERE p.polrelid='ensemble.exposures'::regclass
      AND p.polname='executor_pool' AND NOT p.polpermissive AND p.polcmd='a'
      AND p.polwithcheck IS NOT NULL AND 'ensemble_runtime'::regrole::oid=ANY(p.polroles))
   AND NOT EXISTS(
   SELECT 1 FROM pg_catalog.pg_class c WHERE c.relnamespace='ensemble'::regnamespace
    AND c.relkind IN ('r','p') AND c.relname NOT IN ('migrations','pool_logins','retired_ids') AND NOT (
      c.relrowsecurity AND c.relforcerowsecurity AND
      EXISTS(SELECT 1 FROM pg_catalog.pg_policy p WHERE p.polrelid=c.oid AND p.polname='workspace_boundary'
        AND p.polpermissive AND p.polcmd='*' AND p.polqual IS NOT NULL AND p.polwithcheck IS NOT NULL)
      AND EXISTS(SELECT 1 FROM pg_catalog.pg_policy p WHERE p.polrelid=c.oid AND p.polname='pool_boundary'
        AND NOT p.polpermissive AND p.polcmd='*' AND p.polwithcheck IS NOT NULL AND p.polqual IS NOT NULL
        AND 'ensemble_runtime'::regrole::oid=ANY(p.polroles))))`).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("missing database workspace or process boundary")
	}
	return nil
}
