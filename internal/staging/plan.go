// Package staging renders one isolated workspace from reviewed configuration.
// It never connects to a cluster or reads a model, OIDC or GitHub credential.
package staging

import (
	"errors"
	"net/netip"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/publication"
)

type Plan struct {
	Startup          *StartupCheck  `json:"startupCheck,omitempty"`
	Tenant           string         `json:"tenant"`
	Space            string         `json:"space"`
	DedicatedNodes   bool           `json:"dedicatedNodes,omitempty"`
	WorkerMinDomains int            `json:"workerMinDomains,omitempty"`
	Namespace        string         `json:"namespace"`
	Image            string         `json:"image"`
	ConfigSecret     string         `json:"configSecret"`
	CheckersClaim    string         `json:"checkersClaim,omitempty"`
	OwnerChecksClaim string         `json:"ownerChecksClaim,omitempty"`
	Publisher        *Pool          `json:"publisher,omitempty"`
	Publication      []netip.Prefix `json:"publication,omitempty"`
	API              Pool           `json:"api"`
	Workers          Pool           `json:"workers"`
	Database         Database       `json:"database"`
	Gateway          Gateway        `json:"gateway"`
	DNS              []netip.Prefix `json:"dns"`
	Identity         []netip.Prefix `json:"identity"`
	Providers        []netip.Prefix `json:"providers,omitempty"`
}

type Pool struct {
	Login         string `json:"login"`
	Secret        string `json:"secret"`
	Replicas      int    `json:"replicas"`
	Connections   int    `json:"connections"`
	Slots         int    `json:"slots,omitempty"`
	MatrixThreads int    `json:"matrixChildThreads,omitempty"`
	CPU           int    `json:"cpuMillis"`
	Memory        int    `json:"memoryMiB"`
}

type Database struct {
	CA          string         `json:"caSha256,omitempty"`
	Host        string         `json:"host"`
	Name        string         `json:"name"`
	Port        int            `json:"port"`
	Connections int            `json:"connectionBudget"`
	Addresses   []netip.Prefix `json:"addresses"`
}

type Gateway struct {
	Namespace   string `json:"namespace"`
	Application string `json:"application"`
}

const checksDir = "/run/ensemble/checks"

var (
	label     = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)
	database  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]{0,62}$`)
	digest    = regexp.MustCompile(`^[a-f0-9]{64}$`)
	imagePath = regexp.MustCompile(`^[a-z0-9]+([._-][a-z0-9]+)*(/[a-z0-9]+([._-][a-z0-9]+)*)*$`)
)

func hostname(host string) bool {
	if len(host) > 253 || host == "" {
		return false
	}
	for _, part := range strings.Split(host, ".") {
		if !label.MatchString(part) {
			return false
		}
	}
	return true
}

func pinnedImage(image string) bool {
	name, id, ok := strings.Cut(image, "@sha256:")
	if !ok || len(name) > 255 || !digest.MatchString(id) {
		return false
	}
	registry, repository, ok := strings.Cut(name, "/")
	if !ok || !imagePath.MatchString(repository) {
		return false
	}
	host, port, hasPort := strings.Cut(registry, ":")
	if hasPort {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 || strconv.Itoa(n) != port {
			return false
		}
	}
	return hostname(host) && (hasPort || strings.Contains(host, ".") || host == "localhost")
}

func addresses(ips []netip.Prefix) bool {
	if len(ips) == 0 {
		return false
	}
	seen := map[netip.Prefix]bool{}
	for _, p := range ips {
		if !p.IsValid() || p != p.Masked() || p.Bits() == 0 || p.Addr().Is4In6() || !p.Addr().IsGlobalUnicast() || seen[p] {
			return false
		}
		seen[p] = true
	}
	return true
}

func (p Pool) valid() bool {
	return core.ValidPoolLogin(p.Login) && label.MatchString(p.Secret) && p.Replicas >= 1 && p.Replicas <= 35000 &&
		p.Connections >= 1 && p.Connections <= 262143 && p.CPU >= 1 && p.CPU <= 1_000_000 && p.Memory >= 1 && p.Memory <= 1_000_000
}

func (d Database) valid() bool {
	return (d.CA == "" || digest.MatchString(d.CA)) && hostname(d.Host) && database.MatchString(d.Name) && d.Port >= 1 && d.Port <= 65535 && d.Connections >= 1 && addresses(d.Addresses)
}

func module(file, hash string) bool {
	return path.Clean(file) == file && path.Dir(file) == checksDir && digest.MatchString(hash)
}

// Do not let a secret name override a connection setting, proxy, loader,
// Go runtime environment variable or an operator control.
func safeName(name string) bool {
	for _, prefix := range []string{"ENSEMBLE_", "PG", "GO", "LD_", "DYLD_", "SSL_", "KUBERNETES_", "XDG_"} {
		if strings.HasPrefix(name, prefix) {
			return false
		}
	}
	switch name {
	case "HOME", "PATH", "TZ", "LANG", "TMPDIR", "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY", "REQUEST_METHOD":
		return false
	}
	return name != ""
}

func matrixThreadLimit(w config.Workspace, n int) bool {
	if n == 0 {
		return w.Evaluator == nil || w.Evaluator.Engine == ""
	}
	return n > 0 && n <= 512 && w.Evaluator != nil && w.Evaluator.Matrix != nil
}

func (p Plan) validate(c *config.Config) error {
	if c == nil || c.Demo || len(c.Workspaces) != 1 || c.Validate() != nil {
		return errors.New("need a validated connected configuration for exactly one workspace")
	}
	w := c.Workspaces[0]
	if p.Tenant != w.Tenant || p.Space != w.Space {
		return errors.New("staging plan and customer workspace differ")
	}
	if !label.MatchString(p.Namespace) || p.Namespace == "default" || strings.HasPrefix(p.Namespace, "kube-") ||
		!label.MatchString(p.Gateway.Namespace) || !label.MatchString(p.Gateway.Application) || p.Namespace == p.Gateway.Namespace {
		return errors.New("provide a dedicated namespace and a gateway in a separate namespace")
	}
	if !pinnedImage(p.Image) {
		return errors.New("provide a fully qualified image pinned by SHA-256")
	}
	if !p.API.valid() || !p.Workers.valid() || p.API.Login == p.Workers.Login || !label.MatchString(p.ConfigSecret) ||
		p.ConfigSecret == p.API.Secret || p.ConfigSecret == p.Workers.Secret || p.API.Secret == p.Workers.Secret {
		return errors.New("check resource limits, distinct pool logins and three separate Secret names")
	}
	if p.WorkerMinDomains != 0 && (p.WorkerMinDomains < 2 || p.WorkerMinDomains > p.Workers.Replicas) {
		return errors.New("workerMinDomains must be between two and the worker replica count")
	}
	if p.API.MatrixThreads != 0 || !matrixThreadLimit(w, p.Workers.MatrixThreads) {
		return errors.New("matrix child threads require an opted-in matrix worker and are mandatory for CEL")
	}
	if p.API.Slots != 0 || !w.AllowsSlots(p.Workers.Slots, p.Workers.MatrixThreads) || p.Workers.Slots*p.Workers.Replicas > w.Policy.MaxWorkers {
		return errors.New("choose slots within the process and workspace limits. Only a dedicated one-thread policy checker may exceed 512")
	}
	need := int64(p.Workers.Connections)*int64(p.Workers.Replicas) + int64(p.API.Connections)*int64(p.API.Replicas)
	if err := p.checkPublisher(w); err != nil {
		return err
	}
	if pub := p.Publisher; pub != nil {
		need += int64(pub.Connections) * int64(pub.Replicas)
	}
	if !p.Database.valid() || need > int64(p.Database.Connections) {
		return errors.New("check database host, name, port, addresses and total connection budget")
	}
	external := len(w.Routes) > 0 || w.GitHub != nil && p.Publisher == nil
	if !addresses(p.DNS) || !addresses(p.Identity) || (external && !addresses(p.Providers)) || (!external && len(p.Providers) != 0) {
		return errors.New("provide canonical destination CIDRs for DNS, identity and only the required worker services")
	}
	if !p.startupValid() {
		return errors.New("startup listeners must be distinct private IPv4 addresses in just their own HTTPS ranges")
	}
	if w.Voice {
		return errors.New("this HTTP deployment has no WebRTC media route")
	}
	moduleEvaluator := w.Evaluator != nil && w.Evaluator.Engine == ""
	if (w.Sandbox != nil || moduleEvaluator || len(w.Tools) > 0) != (p.CheckersClaim != "") || p.CheckersClaim != "" && !label.MatchString(p.CheckersClaim) {
		return errors.New("provide a checker volume claim exactly when the worker requires one")
	}
	if w.Sandbox != nil && (!module(w.Sandbox.Module, w.Sandbox.Digest) || !core.ValidID(w.Sandbox.Snapshot)) || moduleEvaluator && !module(w.Evaluator.Module, w.Evaluator.Digest) {
		return errors.New("mount digest-pinned modules directly under " + checksDir)
	}
	if s := w.Sandbox; s != nil && s.Function != nil && (!s.ValidFunction() || !module(s.Function.File, s.Function.SHA256)) {
		return errors.New("mount the private function tests directly under " + checksDir)
	}
	if s := w.Sandbox; s != nil && s.Function != nil && s.Function.Holdout != nil &&
		(!module(s.Function.Holdout.File, s.Function.Holdout.SHA256) || w.GitHub == nil || w.GitHub.Snapshot != s.Snapshot) {
		return errors.New("mount the extra owner checks directly under " + checksDir + " and bind the publication target")
	}
	for _, tool := range w.Tools {
		if !module(tool.Program, tool.Spec.Module) {
			return errors.New("mount pinned analysis tools directly under " + checksDir)
		}
	}
	if err := publication.ValidateDestinations(c); err != nil {
		return err
	}
	for _, name := range append(workerKeys(w), c.OIDC.Secret) {
		if !safeName(name) {
			return errors.New("choose integration secret names separate from runtime or operating system settings")
		}
	}
	return nil
}
