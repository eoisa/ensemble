package staging

import (
	"errors"
	"net/netip"
	"path"
	"slices"
	"strings"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
)

func matchesLogin(w config.Workspace, login, component string) bool {
	if w.ProcessLogins == nil {
		return component == api || component == worker
	}
	r, err := w.ProcessLogins.Role(login)
	return err == nil && (component == api && r == core.APIProcess || component == worker && r == core.TaskProcess || component == publisher && r == core.PublisherProcess)
}

func credentialKeys(w config.Workspace, component string) []string {
	if w.ProcessLogins == nil {
		return workerKeys(w)
	}
	if component == publisher {
		return []string{w.GitHub.Key}
	}
	if component != worker {
		return nil
	}
	return slices.DeleteFunc(workerKeys(w), func(k string) bool { return k == w.GitHub.Key })
}

// Split deployments pin the publisher to a different read-only claim.
// Copy only the checker and contract at their reviewed digests. The extra
// owner examples exist only on this second claim.
func mountedFiles(w config.Workspace, component string) []string {
	var files []string
	if s := w.Sandbox; s != nil {
		if component == publisher {
			if s.Function == nil || s.Function.Holdout == nil {
				return nil
			}
			return []string{s.Module, s.Function.File, s.Function.Holdout.File}
		}
		files = append(files, s.Module)
		if s.Function != nil {
			files = append(files, s.Function.File)
		}
	}
	if component != worker {
		return nil
	}
	if e := w.Evaluator; e != nil && e.Engine == "" {
		files = append(files, e.Module)
	}
	for _, t := range w.Tools {
		files = append(files, t.Program)
	}
	slices.Sort(files)
	return slices.Compact(files)
}

func overlaps(a, b []netip.Prefix) bool {
	for _, l := range a {
		for _, r := range b {
			if l.Overlaps(r) {
				return true
			}
		}
	}
	return false
}

func (p Plan) checkPublisher(w config.Workspace) error {
	pub := p.Publisher
	if w.ProcessLogins == nil {
		if pub != nil || len(p.Publication) != 0 || p.OwnerChecksClaim != "" {
			return errors.New("publication pool requires reviewed process logins")
		}
		return nil
	}
	if pub == nil || w.GitHub == nil || !pub.valid() || pub.MatrixThreads != 0 || pub.Slots < 1 || pub.Slots > core.MaxPoolSlots ||
		!matchesLogin(w, p.API.Login, api) || !matchesLogin(w, p.Workers.Login, worker) || !matchesLogin(w, pub.Login, publisher) ||
		pub.Secret == p.API.Secret || pub.Secret == p.Workers.Secret || pub.Secret == p.ConfigSecret {
		return errors.New("check separate API, worker and publication logins, Secrets and resource limits")
	}
	if pub.Slots*pub.Replicas+p.Workers.Slots*p.Workers.Replicas > w.Policy.MaxWorkers {
		return errors.New("combined worker and publisher slots exceed the workspace limit")
	}
	if !addresses(p.Publication) || overlaps(p.Publication, p.Providers) || overlaps(p.Identity, p.Providers) || overlaps(p.Identity, p.Publication) ||
		p.Database.Port == 443 && (overlaps(p.Database.Addresses, p.Publication) || overlaps(p.Database.Addresses, p.Providers) || overlaps(p.Database.Addresses, p.Identity)) {
		return errors.New("provide disjoint identity, task and publication HTTPS destinations")
	}
	taskFiles, ownerFiles := mountedFiles(w, worker), mountedFiles(w, publisher)
	if len(ownerFiles) == 0 && p.OwnerChecksClaim != "" ||
		len(ownerFiles) != 0 && (!label.MatchString(p.OwnerChecksClaim) || p.OwnerChecksClaim == p.CheckersClaim || slices.Contains(taskFiles, w.Sandbox.Function.Holdout.File)) {
		return errors.New("extra owner checks require a separate publisher claim and exclusive example file")
	}
	for _, file := range append(taskFiles, ownerFiles...) {
		if file == "" || strings.ContainsAny(path.Base(file), "\\\n\r\x00") || strings.HasPrefix(path.Base(file), "..") {
			return errors.New("invalid checker file name for a read-only subPath")
		}
	}
	return nil
}
