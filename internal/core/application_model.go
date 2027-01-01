package core

import (
	"slices"
	"strings"

	"github.com/eoisa/ensemble/internal/fixture"
)

// ApplicationModel pins a desktop owner's local authorization. The host
// keeps its provider, account, model choices and credentials on its side of
// the connection. Each reservation consumes a call, even on interruption.
type ApplicationModel struct {
	Grant    string `json:"grant"`
	MaxCalls int    `json:"maxCalls"`
}

const applicationAccount = "desktop-application"
const interruptedApplication = "Application attempt interrupted, call allowance consumed"

func (e Expense) applicationTurn() bool {
	role, ok := strings.CutPrefix(e.Provider, "application/")
	return ok && e.Account == applicationAccount && e.Reserved == 0 && slices.Contains(ApplicationRoles("change"), role)
}

// An interrupted call consumes its original application allowance and may
// still incur a provider charge in the host. There is no workspace invoice
// to reconcile. Settle these few local holds before the normal fence marks
// externally priced requests unknown. Never release a paid reservation.
func (t *Tx) interruptApplication(m *Mission) {
	for _, e := range list[Expense](t, `SELECT data FROM ensemble.expenses WHERE mission=$1 AND data->>'state'='held'`, m.ID) {
		if e.applicationTurn() {
			if err := t.applyCharge(m, e, interruptedApplication, 0); err != nil {
				t.fail(err)
				return
			}
		}
	}
}

func ApplicationRoles(deliverable string) []string {
	roles := []string{"analyst", "coordinator", "lead", "researcher", "reviewer"}
	if deliverable == "change" {
		roles = append(roles, "builder")
		slices.Sort(roles)
	}
	return roles
}

func (in NewMission) validApplicationModel() bool {
	a := in.ApplicationModel
	return a != nil && ValidID(a.Grant) && len(a.Grant) >= 24 && a.MaxCalls >= 1 && a.MaxCalls <= 64 &&
		in.Mode == Connected && in.Binding != "" && in.Budget >= 0 && !in.Publish && in.LocalModel == "" &&
		(in.Deliverable == "report" || in.Deliverable == "change" && in.Snapshot == fixture.Source().ID) &&
		slices.Equal(in.Roles, ApplicationRoles(in.Deliverable)) && slices.Equal(in.Providers, []string{"application"}) &&
		in.Measurement == nil && in.RepeatPost == "" && in.InvestigationOf == nil &&
		len(in.Tools)+len(in.ToolIDs) == 0 && !in.AccountReadings && in.EvaluationOffers == nil
}

// The provider bills the host directly. Enforce a separate call limit
// instead of fabricating usage or token prices for the workspace ledger.
func (m Mission) ApplicationQuote(role string) (Quote, error) {
	if m.ApplicationModel == nil || m.Mode != Connected || m.Publish ||
		!slices.Contains(m.Roles, role) || !slices.Contains(ApplicationRoles(m.Deliverable), role) {
		return Quote{}, ErrDenied
	}
	const tokens = 65536 + 4096
	return Quote{Provider: "application/" + role, Account: applicationAccount, Tokens: tokens,
		RequestsPerMinute: 60, TokensPerMinute: 60 * tokens, Concurrent: 4}, nil
}

// ApplicationMission checks live authority again before handing a prompt
// to the owner or accepting an answer. A stopped mission can be polled
// for its state, but cannot issue a turn.
func (t *Tx) ApplicationMission(id, grant string) (Mission, error) {
	m, err := t.Mission(id)
	if err != nil {
		return Mission{}, err
	}
	if !t.Actor.Admin() || t.Actor.ID != m.Owner || m.ApplicationModel == nil || m.ApplicationModel.Grant != grant ||
		(m.State == "running" && (!t.activeMission(m) || m.Withheld >= m.Revision)) {
		return Mission{}, ErrDenied
	}
	return m, nil
}
