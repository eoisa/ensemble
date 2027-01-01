package core

import (
	"fmt"
	"maps"
	"slices"
	"time"
)

// A deployment file may contain only part of the installation. Register
// accounts and credentials across files under database uniqueness constraints.
// A conflicting owner remains invisible under RLS. Never return the identity
// of that owner, a secret, or a token fingerprint in the error.
func (t *Tx) bindProviderKeys(d Deployment) error {
	if len(d.ProviderKeys) == 0 {
		return nil
	}
	if d.Demo {
		return ErrDenied
	}
	accounts := map[string]bool{}
	for credential, account := range d.ProviderKeys {
		if len(credential) != 64 || len(account) != 64 {
			return ErrInvalid
		}
		accounts[account] = true
	}
	// Before the stable account ID existed, historic reservations used a
	// digest of the API key. They cannot be attributed to a different quota.
	var pending bool
	t.read(`SELECT EXISTS(
  SELECT 1 FROM ensemble.expenses e WHERE
    (e.data->>'provider' LIKE 'openai/%' OR e.data->>'provider' LIKE 'anthropic/%')
    AND (e.reserved_at>$1 OR e.data->>'state'<>'settled')
    AND NOT EXISTS (SELECT 1 FROM ensemble.provider_accounts p WHERE p.account=e.data->>'account')
 )`, &pending, t.Now.Add(-time.Minute))
	if pending {
		return fmt.Errorf("%w: reconcile legacy provider reservations and let their rolling minute expire", ErrConflict)
	}
	conflict := fmt.Errorf("%w: provider account or credential already has an incompatible binding", ErrConflict)
	// Use a stable acquisition order across concurrent initializers.
	for _, account := range slices.Sorted(maps.Keys(accounts)) {
		t.exec("INSERT INTO ensemble.provider_accounts(tenant,space,account) VALUES($1,$2,$3) ON CONFLICT DO NOTHING", t.Tenant, t.Space, account)
		var belongs bool
		if !t.read("SELECT true FROM ensemble.provider_accounts WHERE account=$1", &belongs, account) || !belongs {
			return conflict
		}
	}
	for _, credential := range slices.Sorted(maps.Keys(d.ProviderKeys)) {
		account := d.ProviderKeys[credential]
		t.exec("INSERT INTO ensemble.provider_keys(tenant,space,account,credential) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING", t.Tenant, t.Space, account, credential)
		var belongs bool
		if !t.read("SELECT true FROM ensemble.provider_keys WHERE account=$1 AND credential=$2", &belongs, account, credential) || !belongs {
			return conflict
		}
	}
	return t.failure
}
