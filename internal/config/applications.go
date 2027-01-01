package config

import (
	"errors"

	"github.com/eoisa/ensemble/internal/core"
)

// Registration limits which public clients a person may approve. An ID is
// not a credential. Sign-in requires a fresh session and a one-use exchange.
type Application struct {
	ID   string `json:"id"`
	Full bool   `json:"full,omitempty"`
}

func (w *Workspace) Allows(id, access string) bool {
	if w != nil {
		for _, app := range w.Applications {
			if app.ID == id && (access == "workflows" || access == "full" && app.Full) {
				return true
			}
		}
	}
	return false
}

func (w *Workspace) validateApplications(desktop bool) error {
	registered := map[string]bool{}
	for _, app := range w.Applications {
		if registered[app.ID] || !core.ValidID(app.ID) {
			return errors.New("invalid or duplicate application")
		}
		registered[app.ID] = true
	}
	if desktop && (len(w.Applications) != 1 || len(w.Accounts) != 1 || !w.Accounts[0].Admin() || w.Accounts[0].KeyDigest == "" || w.Accounts[0].Subject != "" ||
		len(w.Routes) > 0 || w.GitHub != nil || w.ProcessLogins != nil || w.Voice || w.Sandbox != nil || w.Evaluator != nil || len(w.Tools) > 0) {
		return errors.New("a desktop workspace requires one application, one local owner credential and no hosted integrations")
	}
	return nil
}
