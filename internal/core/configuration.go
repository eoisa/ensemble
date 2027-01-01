package core

import (
	"context"
	"errors"
	"fmt"
	"maps"
)

var ErrConfiguration = errors.New("workspace configuration differs from the deployment in PostgreSQL")

// Deployment describes a full operator-controlled policy for a workspace.
// Principals contains stable identity digests, never browser or API secrets.
type Deployment struct {
	ProcessLogins *ProcessLogins
	Scope
	Policy       Workspace
	Members      []Member
	Principals   map[string]string
	ProviderKeys map[string]string
	Prices       map[string]Quote
	Digest       string
	Binding      string
	Demo         bool
}

type configPin struct {
	Incarnation string           `json:"incarnation"`
	Pending     bool             `json:"pending"`
	Version     int64            `json:"version"`
	Digest      string           `json:"digest"`
	Binding     string           `json:"-"`
	Prices      map[string]Quote `json:"-"`
}

func (t *Tx) pin() configPin {
	var pin configPin
	t.read("SELECT jsonb_build_object('version',config_version,'digest',config_digest,'incarnation',incarnation,'pending',recovery_pending) FROM ensemble.workspaces", &pin)
	return pin
}

// Bind returns a serving handle fenced to the current deployment versions.
// Every subsequent transaction checks the pin under the workspace lock or
// in the authorized read snapshot. An A -> B -> A rollback cannot un-fence A.
func (s *Store) Bind(ctx context.Context, deployments []Deployment) (*Store, error) {
	if len(deployments) == 0 || s.pins != nil {
		return nil, ErrInvalid
	}
	// Preserve the capabilities probed on this database connection. A
	// worker must see the same stop signal before and after deployment binding.
	role, err := s.processFor(ctx, deployments)
	if err != nil {
		return nil, err
	}
	bound := &Store{
		process: role,
		Pool:    s.Pool, instance: s.instance, poolTag: s.poolTag, textMode: s.textMode,
		stopHints: s.stopHints, writers: s.writers, pins: make(map[Scope]configPin, len(deployments)),
	}
	for _, d := range deployments {
		err := s.run(ctx, Principal{Scope: d.Scope}, txRead, func(t *Tx) error {
			pin := t.pin()
			if pin.Pending {
				return ErrRecovery
			}
			if pin.Version < 1 || len(d.Digest) != 64 || pin.Digest != d.Digest {
				return ErrConfiguration
			}
			pin.Binding = d.Binding
			pin.Prices = maps.Clone(d.Prices)
			bound.pins[d.Scope] = pin
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("%s/%s: %w", d.Tenant, d.Space, err)
		}
	}
	return bound, nil
}

// Ready checks the same per-workspace fencing used by admission, without
// exposing tenant identities through the health endpoint.
func (s *Store) Ready(ctx context.Context) error {
	if len(s.pins) == 0 {
		return s.Pool.Ping(ctx)
	}
	for scope := range s.pins {
		if err := s.run(ctx, Principal{Scope: scope}, txRead, func(*Tx) error { return nil }); err != nil {
			return err
		}
	}
	return nil
}

// Configure applies a complete membership list and limits for one workspace.
// Initial bootstrapping is additive only. Existing deployments require an
// explicit sync. Each workspace is independent and updates atomically.
func (s *Store) Configure(ctx context.Context, d Deployment, sync bool) error {
	if s.pins != nil || !d.Scope.Valid() || d.Policy.ID != d.Space || d.Policy.MaxWorkers < 1 ||
		d.Policy.Budget < 1 || d.Policy.Held != 0 || d.Policy.Spent != 0 || d.Policy.Frozen ||
		d.Policy.Revision != 0 || len(d.Digest) != 64 || len(d.Binding) != 64 {
		return ErrInvalid
	}
	return s.run(ctx, Principal{Scope: d.Scope}, txSetup, func(t *Tx) error {
		if t.Workspace.ID == "" {
			// Re-read after the insert to serialize concurrent initializers.
			t.exec("INSERT INTO ensemble.workspaces(tenant,space,data) VALUES($1,$2,$3) ON CONFLICT DO NOTHING", d.Tenant, d.Space, d.Policy)
			if !t.read("SELECT data FROM ensemble.workspaces FOR UPDATE", &t.Workspace) {
				return ErrConflict
			}
		}
		pin := t.pin()
		if pin.Version > 0 && pin.Digest == d.Digest {
			return nil
		}
		var legacy bool
		t.read("SELECT EXISTS(SELECT 1 FROM ensemble.members)", &legacy)
		if !sync && (pin.Version > 0 || legacy && !d.Demo) {
			return fmt.Errorf("%w. Verify the complete member list and run ensemble sync", ErrConfiguration)
		}
		if d.Policy.SinglePilot && !t.Workspace.SinglePilot {
			var used bool
			if !t.read("SELECT EXISTS(SELECT 1 FROM ensemble.missions WHERE tenant=$1 AND space=$2)", &used, t.Tenant, t.Space) || used || t.Workspace.Held != 0 || t.Workspace.Spent != 0 {
				return fmt.Errorf("%w: singlePilot needs a fresh workspace without prior missions or charges", ErrConfiguration)
			}
		}
		if d.Policy.Budget < t.Workspace.Held+t.Workspace.Spent {
			return fmt.Errorf("%w: budget below spent and reserved charges", ErrLimit)
		}
		if err := t.bindProviderKeys(d); err != nil {
			return err
		}
		if err := t.syncPrincipals(d); err != nil {
			return err
		}
		if legacy {
			// Queued leases and publication claims must not outlive a policy
			// change. Preserve unsettled liabilities until reconciliation.
			t.exec("DELETE FROM ensemble.login_challenges")
			t.suspendWorkflows("")
			t.exec("UPDATE ensemble.sessions SET revoked=$1 WHERE revoked IS NULL", t.Now)
			t.exec(`UPDATE ensemble.reviews SET data=jsonb_set(data,'{expires}',to_jsonb($1::timestamptz))
         WHERE (data->>'expires')::timestamptz>$1`, t.Now)
			t.exec("UPDATE ensemble.members SET forum_cursor=forum_cursor+1")
			for _, m := range list[Mission](t, `SELECT data FROM ensemble.missions WHERE data->>'state' NOT IN ('cancelled','delivered','failed','archived')`) {
				m.Slots = min(m.Slots, d.Policy.MaxWorkers)
				if !d.Policy.AllowLarge {
					m.Slots = min(m.Slots, 1000)
				}
				t.invalidate(&m, "paused", "Deployment policy changed. Review access and any outstanding charges.")
			}
		}
		w := d.Policy
		w.Frozen = t.Workspace.Frozen
		w.Spent = t.Workspace.Spent
		w.Held = t.Workspace.Held
		w.Revision = t.Workspace.Revision + 1
		t.exec("UPDATE ensemble.workspaces SET data=$1,config_version=config_version+1,config_digest=$2", w, d.Digest)
		t.record(Event{Kind: "configuration.applied", Private: true, Detail: fmt.Sprintf("Version %d · %d configured accounts", pin.Version+1, len(d.Members))})
		return t.failure
	})
}

func (t *Tx) syncPrincipals(d Deployment) error {
	current := map[string]Member{}
	type stored struct {
		Member  Member `json:"member"`
		Subject string `json:"subject"`
	}
	seen := map[string]string{}
	for _, v := range list[stored](t, `SELECT jsonb_build_object('member',data,'subject',coalesce(principal_digest,'')) FROM ensemble.members`) {
		current[v.Member.ID] = v.Member
		if v.Subject != "" {
			seen[v.Subject] = v.Member.ID
			if proposed, ok := d.Principals[v.Member.ID]; ok && proposed != v.Subject {
				return fmt.Errorf("%w: existing member cannot be rebound to another identity", ErrConflict)
			}
		}
	}
	activeAdmin := false
	selected := map[string]bool{}
	for _, m := range d.Members {
		digest := d.Principals[m.ID]
		if len(digest) != 64 || selected[m.ID] || !ValidID(m.ID) || m.ID == "ensemble-system" ||
			!(m.Admin() || m.Role == "security" || m.Role == "member" || m.Role == "service") ||
			m.Revision != 0 || m.Suspended || !validText(m.Name, 160) {
			return ErrInvalid
		}
		if name := seen[digest]; name != "" && name != m.ID {
			return fmt.Errorf("%w: identity already has another member ID", ErrConflict)
		}
		selected[m.ID] = true
		seen[digest] = m.ID
		if old, ok := current[m.ID]; ok {
			m.Revision = old.Revision
			m.Suspended = old.Suspended
			if m != old {
				m.Revision++
			}
		}
		activeAdmin = activeAdmin || (m.Admin() && !m.Disabled && !m.Suspended)
		t.exec(`INSERT INTO ensemble.members(tenant,space,id,data,principal_digest) VALUES ($1,$2,$3,$4,$5)
     ON CONFLICT(tenant,space,id) DO UPDATE SET data=excluded.data,principal_digest=excluded.principal_digest`, t.Tenant, t.Space, m.ID, m, digest)
	}
	if !activeAdmin {
		return invalid("a workspace must retain a current administrator")
	}
	for id, m := range current {
		if !selected[id] && !m.Disabled {
			m.Disabled = true
			m.Revision++
			t.save("members", id, m)
		}
	}
	return t.failure
}
