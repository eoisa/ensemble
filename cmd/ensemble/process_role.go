package main

import (
	"errors"
	"os"

	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
)

// Startup checks nominal secret names only. Orchestrators must also
// prevent cross-mounts and restrict each process's network destinations.
func checkProcess(c *config.Config, role core.ProcessRole, apiOnly, workerOnly bool) error {
	split := len(c.Workspaces) == 1 && c.Workspaces[0].ProcessLogins != nil
	if !split {
		if role != core.Combined {
			return core.ErrPoolLogin
		}
		return nil
	}
	if c.Demo || c.OIDC == nil || apiOnly == workerOnly || role == core.Combined || apiOnly != (role == core.APIProcess) {
		return core.ErrPoolLogin
	}
	w := c.Workspaces[0]
	if w.GitHub == nil || !w.ProcessLogins.Valid() || (workerOnly && role != core.TaskProcess && role != core.PublisherProcess) {
		return core.ErrPoolLogin
	}
	if login := os.Getenv("ENSEMBLE_POOL_LOGIN"); login != "" {
		selected, err := w.ProcessLogins.Role(login)
		if err != nil || selected != role {
			return core.ErrPoolLogin
		}
	}
	err := errors.New("remove credentials for other process roles before starting this process")
	if os.Getenv("ENSEMBLE_ADMIN_URL") != "" || role != core.APIProcess && os.Getenv(c.OIDC.Secret) != "" ||
		role != core.PublisherProcess && os.Getenv(w.GitHub.Key) != "" {
		return err
	}
	if role != core.TaskProcess {
		for _, route := range w.Routes {
			if os.Getenv(route.Secret) != "" {
				return err
			}
		}
	}
	return nil
}

// Independent durable consumers avoid a publisher acknowledging the only
// task hint, or a task worker acknowledging the only release hint.
func workerGroup(role core.ProcessRole) string {
	group := "default"
	if role == core.TaskProcess || role == core.PublisherProcess {
		group = string(role)
	}
	return env("ENSEMBLE_WORKER_GROUP", group)
}
