package staging

import (
	"crypto/x509"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/strictjson"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The manifest carries the expected deployment, separate from the Secret
// holding the mounted configuration. This catches accidental substitutions
// before a pod starts. PostgreSQL still enforces the role and policy binding.
const Environment = "ENSEMBLE_STAGE_BINDING"
const api = "api"
const worker = "worker"
const publisher = "publisher"

const rootFile = "database-ca.pem"

type binding struct {
	CA            string `json:"caSha256,omitempty"`
	Policy        string `json:"policy"`
	Component     string `json:"component"`
	Login         string `json:"login"`
	Host          string `json:"host"`
	Database      string `json:"database"`
	Port          int    `json:"port"`
	Connections   int    `json:"connections"`
	Slots         int    `json:"slots"`
	MatrixThreads int    `json:"matrixChildThreads,omitempty"`
}

func (p Plan) binding(policy, kind string, pool Pool) string {
	spec := binding{CA: p.Database.CA, Policy: policy, Component: kind, Login: pool.Login, Host: p.Database.Host, Database: p.Database.Name, Port: p.Database.Port, Connections: pool.Connections, Slots: pool.Slots, MatrixThreads: pool.MatrixThreads}
	b, _ := json.Marshal(spec) // Only strings and integers.
	return string(b)
}

func workerKeys(w config.Workspace) []string {
	var names []string
	for _, route := range w.Routes {
		names = append(names, route.Secret)
	}
	if w.GitHub != nil {
		names = append(names, w.GitHub.Key)
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// Check runs before opening the API or worker database pool. Never echo
// the supplied binding, DSN, provider credentials or an underlying parse
// error that could contain any of them.
func Check(c *config.Config, command, raw string, get func(string) string) error {
	var b binding
	if strictjson.Decode(strings.NewReader(raw), &b, 4096) != nil || c == nil || c.Demo || len(c.Workspaces) != 1 || c.Validate() != nil ||
		c.Installation()[0].Digest != b.Policy || !hostname(b.Host) || !database.MatchString(b.Database) ||
		b.Port < 1 || b.Port > 65535 || b.Connections < 1 || b.Connections > 262143 || !core.ValidPoolLogin(b.Login) || get("ENSEMBLE_POOL_LOGIN") != b.Login {
		return errors.New("staged workspace configuration or login differs from the deployment")
	}
	for _, v := range []string{"ENSEMBLE_ADMIN_URL", "ENSEMBLE_NATS_URL", "ENSEMBLE_DEVICE_SOCKET", "ENSEMBLE_DEVICE_CHECKER", "ENSEMBLE_EVALUATOR", "ENSEMBLE_VOICE_BIN", "ENSEMBLE_VOICE_MODEL"} {
		if get(v) != "" {
			return errors.New("unexpected service or administrative access in staged workload")
		}
	}
	w := c.Workspaces[0]
	if !matchesLogin(w, b.Login, b.Component) {
		return errors.New("staged login does not match the process role")
	}
	switch b.Component {
	case api:
		if b.MatrixThreads != 0 || get("ENSEMBLE_MATRIX_CHILD_THREADS") != "" || (command != "serve" && command != "probe") || get("ENSEMBLE_API_ONLY") != "true" || get("ENSEMBLE_WORKERS") != "" || b.Slots != 0 ||
			get("ENSEMBLE_LISTEN") != "0.0.0.0:7310" || get(c.OIDC.Secret) == "" {
			return errors.New("staged API settings differ from the deployment")
		}
		for _, v := range workerKeys(w) {
			if get(v) != "" {
				return errors.New("worker credential in staged API environment")
			}
		}
	case worker, publisher:
		expected := ""
		if b.MatrixThreads != 0 {
			expected = strconv.Itoa(b.MatrixThreads)
		}
		if b.Component == publisher && b.MatrixThreads != 0 || b.Component == worker && !matrixThreadLimit(w, b.MatrixThreads) || get("ENSEMBLE_MATRIX_CHILD_THREADS") != expected {
			return errors.New("staged worker matrix settings differ from the deployment")
		}
		if command != "worker" || get("ENSEMBLE_API_ONLY") != "" || get("ENSEMBLE_LISTEN") != "" || !w.AllowsSlots(b.Slots, b.MatrixThreads) || get("ENSEMBLE_WORKERS") != strconv.Itoa(b.Slots) || get(c.OIDC.Secret) != "" {
			return errors.New("staged worker settings differ from the deployment")
		}
		wanted := credentialKeys(w, b.Component)
		for _, v := range workerKeys(w) {
			if slices.Contains(wanted, v) != (get(v) != "") {
				return errors.New("missing or unexpected credential in staged worker environment")
			}
		}
	default:
		return errors.New("unknown deployment component")
	}
	pool, err := pgxpool.ParseConfig(get("ENSEMBLE_DATABASE_URL"))
	if err != nil || get("ENSEMBLE_DATABASE_URL") == "" || int(pool.MaxConns) != b.Connections ||
		pool.MinConns < 0 || pool.MinIdleConns < 0 || pool.MinConns > pool.MaxConns || pool.MinIdleConns > pool.MaxConns {
		return errors.New("check the staged database URL and pool_max_conns")
	}
	db := pool.ConnConfig
	if db.User != b.Login || db.Host != b.Host || db.Database != b.Database || int(db.Port) != b.Port || len(db.Fallbacks) != 0 ||
		db.TLSConfig == nil || db.TLSConfig.InsecureSkipVerify || db.TLSConfig.ServerName != b.Host {
		return errors.New("staged database requires one matching host, database and login with verified TLS")
	}
	if b.CA != "" {
		policyFile := get("ENSEMBLE_CONFIG")
		roots := x509.NewCertPool()
		raw, err := os.ReadFile(filepath.Join(filepath.Dir(policyFile), rootFile))
		if err != nil || !filepath.IsAbs(policyFile) || core.Digest(raw) != b.CA || !roots.AppendCertsFromPEM(raw) || db.TLSConfig.RootCAs == nil || !roots.Equal(db.TLSConfig.RootCAs) {
			return errors.New("check the staged database CA file, digest and sslrootcert setting")
		}
	}
	return nil
}
