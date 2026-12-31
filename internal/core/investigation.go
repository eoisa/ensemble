package core

import (
	"slices"
	"strings"
)

// MissionRef identifies a delivered revision in this workspace. The reference
// is for the human's audit trail. It is not a request for the earlier inputs.
type MissionRef struct {
	ID         string `json:"id"`
	Revision   int    `json:"revision"`
	Generation int    `json:"generation"`
}

func (t *Tx) checkInvestigation(in NewMission) error {
	ref := in.InvestigationOf
	if ref == nil {
		return nil
	}
	if !ValidID(ref.ID) || !strings.HasPrefix(ref.ID, "mission_") || ref.Revision < 1 || ref.Generation < 1 {
		return ErrInvalid
	}
	if !t.Actor.human() || !t.Actor.Admin() || in.Snapshot == "" || in.Budget <= 0 ||
		in.Deliverable != "report" || in.Publish || in.RepairLimit != 0 || in.Measurement != nil ||
		in.ReviewSlots != 0 || in.ReviewLarge || in.Forum || in.TeamOnly || len(in.Follow) != 0 ||
		len(in.Tools)+len(in.ToolIDs)+len(in.Editable) != 0 || in.RepeatPost != "" || in.RequireCheck ||
		(in.Mode != Connected && !(in.Mode == Local && in.LocalModel == DeviceModel)) {
		return ErrDenied
	}
	prev, err := t.Mission(ref.ID)
	if err != nil {
		return err
	}
	if prev.Owner != t.Actor.ID || !t.ownerAuthorized(prev) {
		return ErrDenied
	}
	if prev.Revision != ref.Revision || prev.Generation != ref.Generation || prev.State != "delivered" {
		return ErrConflict
	}
	if prev.Withheld >= prev.Revision || !t.sourcesClear(prev) || t.openIncident(prev.ID) || t.unsettled(prev.ID) {
		return ErrDenied
	}
	if prev.Snapshot != in.Snapshot || prev.SourceReview != in.SourceReview || in.Mode != prev.Mode ||
		in.LocalModel != prev.LocalModel || in.Binding == "" || in.Binding != prev.Binding ||
		in.Budget > prev.BaseBudget || prev.Corpus != nil || prev.RepeatPost != "" {
		return ErrDenied
	}
	// The server selects current connected routes. Do not send this source
	// to a role or provider that was outside the delivered mission's scope.
	if in.Mode == Connected {
		if !slices.Contains(in.Roles, "lead") || len(in.Providers) == 0 {
			return ErrDenied
		}
		for _, role := range in.Roles {
			if role == "builder" || !slices.Contains(prev.Roles, role) {
				return ErrDenied
			}
		}
		for _, provider := range in.Providers {
			if !slices.Contains(prev.Providers, provider) {
				return ErrDenied
			}
		}
	}
	return nil
}

// Add reciprocal links without modifying the delivered mission's end time,
// worker history, evidence, budget, outcome or planned interval.
func (t *Tx) linkInvestigation(m Mission) {
	if ref := m.InvestigationOf; ref != nil {
		msg := Message{ID: ID("msg"), Mission: ref.ID, Revision: ref.Revision, Author: t.Actor.ID,
			At: t.Now, Kind: "investigation", Investigation: m.ID, Text: "Requested a separate report on the original snapshot."}
		t.save("messages", msg.ID, msg, ref.ID)
		t.Event(ref.ID, "investigation.requested", m.ID)
		t.Event(m.ID, "investigation.source", ref.ID)
	}
}
