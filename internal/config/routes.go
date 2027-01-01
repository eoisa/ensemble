package config

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"strings"

	"github.com/eoisa/ensemble/internal/core"
)

// QuotaID identifies one operator-approved billing and rate-limit pool.
// Keys can rotate or differ by role. Neither event starts a new minute.
func (r Route) QuotaID() string {
	return core.Digest([]byte("ensemble-account-v1\x00" + r.Provider + "\x00" + r.AccountID))
}

// Only workers have the credential. Compare the exact bytes that will be
// sent, including on each dispatch after admission, without exposing them.
func (r Route) Matches(key string) bool {
	actual, ok := ModelKeyDigest(key)
	return ok && core.ValidID(r.AccountID) && subtle.ConstantTimeCompare([]byte(actual), []byte(r.KeyDigest)) == 1
}

func ModelKeyDigest(key string) (string, bool) {
	if len(key) == 0 || len(key) > 8192 {
		return "", false
	}
	for i := range len(key) {
		if key[i] < '!' || key[i] > '~' {
			return "", false
		}
	}
	return core.Digest([]byte(key)), true
}

type accountLimits struct {
	scope                         core.Scope
	requests, tokens, concurrency int
}

// ValidateRoutes runs without reading secrets. Initializers and API-only
// hosts must reject ambiguous routing before binding a deployment.
func (c Config) ValidateRoutes() error {
	accounts := map[string]accountLimits{}
	secrets := map[string]string{}
	credentials := map[string]string{}
	for _, name := range []string{"ENSEMBLE_DATABASE_URL", "ENSEMBLE_ADMIN_URL", "ENSEMBLE_NATS_URL", "ENSEMBLE_NATS_CREDS", "ENSEMBLE_TOKEN", "ENSEMBLE_CONFIG", "ENSEMBLE_EVALUATOR", "ENSEMBLE_DEVICE_CHECKER", "ENSEMBLE_DEVICE_SOCKET"} {
		secrets[name] = "control"
	}
	if c.OIDC != nil {
		if secrets[c.OIDC.Secret] != "" {
			return errors.New("the OIDC client secret requires a dedicated reference")
		}
		secrets[c.OIDC.Secret] = "identity"
	}
	for _, w := range c.Workspaces {
		if w.GitHub != nil {
			if err := w.ValidateCorrections(); err != nil {
				return err
			}
			if !envPattern.MatchString(w.GitHub.Key) || secrets[w.GitHub.Key] != "" && secrets[w.GitHub.Key] != "github" {
				return errors.New("invalid or reused GitHub secret reference")
			}
			secrets[w.GitHub.Key] = "github"
		}
		for _, user := range w.Accounts {
			if user.KeyDigest != "" {
				credentials[user.KeyDigest] = "service"
			}
		}
	}
	for _, w := range c.Workspaces {
		if len(w.Routes) > 0 {
			if c.Demo {
				return errors.New("provider execution requires a hosted deployment")
			}
			if _, ok := w.Routes["lead"]; !ok {
				return errors.New("no lead route configured")
			}
		}
		for role, r := range w.Routes {
			switch role {
			case "lead", "coordinator", "analyst", "researcher", "builder", "reviewer":
			default:
				return fmt.Errorf("unknown role %q", role)
			}
			if (r.Provider != "openai" && r.Provider != "anthropic") || !core.ValidID(r.Model) || r.ReceiptModel != "" && !core.ValidID(r.ReceiptModel) || !core.ValidID(r.AccountID) || !envPattern.MatchString(r.Secret) || !digestPattern.MatchString(r.KeyDigest) || strings.Trim(r.KeyDigest, "0") == "" {
				return fmt.Errorf("invalid model, account or credential binding for %s", role)
			}
			if r.InputRate < 1 || r.InputRate > 1e11 || r.OutputRate < 1 || r.OutputRate > 1e11 || r.MaxInput < 6000 || r.MaxInput > 2_000_000 || r.MaxOutput < 128 || r.MaxOutput > 200_000 || r.Requests < 1 || r.Tokens < r.MaxInput+r.MaxOutput || r.Concurrency < 1 {
				return fmt.Errorf("missing or unsafe limits for %s", role)
			}
			id := r.QuotaID()
			limits := accountLimits{w.Scope, r.Requests, r.Tokens, r.Concurrency}
			if old, ok := accounts[id]; ok && old != limits {
				return errors.New("shared provider routes require one workspace and consistent account limits")
			}
			if old, ok := secrets[r.Secret]; ok && old != r.KeyDigest {
				return errors.New("a model secret reference must have one purpose and credential")
			}
			if old, ok := credentials[r.KeyDigest]; ok && old != id {
				return errors.New("a model credential must belong to one provider account")
			}
			accounts[id] = limits
			secrets[r.Secret] = r.KeyDigest
			credentials[r.KeyDigest] = id
		}
	}
	return nil
}

// Cost rounds up in integer microdollars. Callers validate the configured
// ceilings and reject usage outside those limits before pricing it.
func (r Route) Cost(input, output int) int64 {
	return (int64(input)*r.InputRate + int64(output)*r.OutputRate + 999999) / 1_000_000
}

func (r Route) Quote() core.Quote {
	return core.Quote{Provider: r.Provider + "/" + r.Model, Account: r.QuotaID(), MaxCost: r.Cost(r.MaxInput, r.MaxOutput), Tokens: r.MaxInput + r.MaxOutput, RequestsPerMinute: r.Requests, TokensPerMinute: r.Tokens, Concurrent: r.Concurrency}
}
