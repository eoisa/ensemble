package core

import "time"

// LaunchPreview describes a proposed mission at one authorized database
// snapshot. Only the static terms go into ID. The remaining counts are
// observations, never a promise of availability or an admission ticket.
// PilotLaunch is a small, exportable record of a checked draft. The
// preview identifier binds the normalized goal, actor, limits and exact
// deployment. It carries no authorization to submit the mission.
type PilotLaunch struct {
	SinglePilot     bool      `json:"singlePilot,omitempty"`
	RequireEachFile bool      `json:"requireEachFile,omitempty"`
	Preview         string    `json:"previewId"`
	At              time.Time `json:"at"`
	Scope           Scope     `json:"scope"`
	Snapshot        string    `json:"snapshot"`
	Binding         string    `json:"binding"`
	SourceReview    string    `json:"sourceReview"`
	Budget          int64     `json:"budget"`
	OwnerChecks     bool      `json:"ownerChecksRequired"`
}

type LaunchPreview struct {
	SinglePilot     bool            `json:"singlePilot,omitempty"`
	RequireEachFile bool            `json:"requireEachFile,omitempty"`
	Pilot           *PilotLaunch    `json:"pilot,omitempty"`
	Readings        []ReadingLabel  `json:"readings,omitempty"`
	ReadingReserve  int64           `json:"readingReserve,omitempty"`
	RequireHoldout  bool            `json:"requireHoldout,omitempty"`
	AssignFiles     bool            `json:"assignFiles,omitempty"`
	ID              string          `json:"id"`
	At              time.Time       `json:"at"`
	Mode            string          `json:"mode"`
	Snapshot        string          `json:"snapshot"`
	Source          string          `json:"source"`
	Base            string          `json:"base"`
	Files           int             `json:"files"`
	Deliverable     string          `json:"deliverable"`
	Budget          int64           `json:"budget"`
	Remaining       int64           `json:"workspaceRemaining"`
	Slots           int             `json:"slots"`
	Available       int             `json:"availableSlots"`
	RecentWorkers   int             `json:"recentProcesses"`
	ReadySeconds    int             `json:"checkinSeconds"`
	LeadStatus      string          `json:"leadStatus"`
	LeadReserve     int64           `json:"leadReserve"`
	LocalCalls      int             `json:"localCalls,omitempty"`
	Routes          []RouteCapacity `json:"routes"`
	Publish         bool            `json:"publish"`
	Forum           bool            `json:"forum"`
	WaitForOwner    bool            `json:"waitForOwner"`
}

// Checking a draft never submits it. This path is also run inside a
// PostgreSQL read-only transaction at the HTTP boundary.
func (t *Tx) PreviewLaunch(in NewMission) (LaunchPreview, error) {
	if in.PreviewID != "" || !t.Actor.Admin() || !t.Actor.human() ||
		(in.Mode != Connected && !(in.Mode == Evaluation && in.AccountReadings) && !(in.Mode == Local && in.LocalModel == DeviceModel)) {
		return LaunchPreview{}, ErrDenied
	}
	var v LaunchPreview
	_, err := t.prepareMission(in, &v)
	if err != nil {
		return LaunchPreview{}, err
	}
	return v, t.failure
}

func (m Mission) pilotEligible() bool {
	return m.Mode == Connected && m.Publish && m.Deliverable == "change" && !m.WaitForOwner && m.SourceReview != ""
}

// Only Create consumes a start. Its ordinary workspace writer lock
// serializes this existence check and the inserted mission. Command has
// already handled a retry with the same actor, key and body. A preview
// can become stale, so always repeat the check on the write path.
func (t *Tx) checkSinglePilot(in NewMission, preview *LaunchPreview) error {
	if !t.Actor.Admin() || !t.Actor.human() {
		return ErrDenied
	}
	if in.Mode != Connected || !in.Publish || in.SourceReview == "" || (preview == nil && in.PreviewID == "") {
		return invalid("this workspace allows one checked GitHub change. Review the approved source and check limits before starting")
	}
	var used bool
	if !t.read("SELECT EXISTS(SELECT 1 FROM ensemble.missions WHERE tenant=$1 AND space=$2)", &used, t.Tenant, t.Space) {
		return ErrConflict
	}
	if used {
		return invalid("this workspace has already started its pilot. Open the original mission")
	}
	return nil
}

func (t *Tx) checkLaunch(in NewMission, m *Mission, source storedSource, preview *LaunchPreview) error {
	if t.Workspace.SinglePilot && !m.pilotEligible() {
		return invalid("choose a verified change and resolve the owner question before this pilot")
	}
	if preview == nil && in.PreviewID == "" {
		return nil
	}
	if !t.Actor.Admin() || !t.Actor.human() || (m.Mode != Connected && !m.ChoosingOnAccount() && m.LocalModel != DeviceModel) {
		return ErrDenied
	}
	pin := t.pin()
	if t.failure != nil {
		return t.failure
	}
	if pin.Pending {
		return ErrRecovery
	}
	reviewed := in.PreviewID
	in.PreviewID = ""
	// The binding and operator-derived routes are hidden from request
	// JSON. Pin them here together with the original normalized input.
	id := fingerprint([]any{"launch-v1", t.Tenant, t.Space, t.Actor.ID, t.Workspace.Revision, pin, in,
		m.Binding, m.SourceReview, m.Roles, m.Providers, m.Editable, m.Tools, m.DetachedPair,
		m.WaitForOwner, m.Slots, source.Hash()})
	if m.ChoosingOnAccount() {
		c := m.EvaluationChoice
		id = fingerprint([]any{"launch-readings-v1", id, c.Options, c.Readers})
	}
	if m.AssignFiles {
		id = fingerprint([]string{"file-assignments-v1", id})
	}
	if m.RequireHoldout {
		id = fingerprint([]string{"owner-acceptance-v1", id})
	}
	if m.RequireEachFile {
		id = fingerprint([]string{"owner-file-omission-v1", id})
	}
	if preview == nil {
		if reviewed != id {
			return invalid("the launch settings have changed. Check this request again")
		}
		m.PreviewID = reviewed
		m.SinglePilot = t.Workspace.SinglePilot
		return nil
	}
	f, err := t.preview(*m)
	if err != nil {
		return err
	}
	workers, err := t.Fleet("")
	if err != nil {
		return err
	}
	*preview = LaunchPreview{
		SinglePilot: t.Workspace.SinglePilot,
		ID:          id, At: t.Now, Mode: m.Mode, Snapshot: m.Snapshot, Source: source.Name, Base: source.Base, Files: len(source.Files),
		Deliverable: m.Deliverable, Budget: m.Budget, Remaining: f.WorkspaceRemaining, Slots: m.Slots, Available: f.Free,
		RecentWorkers: workers.Recent, ReadySeconds: workers.WindowSeconds, Routes: f.Routes,
		RequireEachFile: m.RequireEachFile, RequireHoldout: m.RequireHoldout, AssignFiles: m.AssignFiles, Publish: m.Publish, Forum: m.Forum, WaitForOwner: m.WaitForOwner,
	}
	if m.pilotEligible() {
		preview.Pilot = &PilotLaunch{SinglePilot: t.Workspace.SinglePilot, Preview: id, At: t.Now.UTC(), Scope: t.Scope, Snapshot: m.Snapshot, Binding: m.Binding,
			SourceReview: m.SourceReview, Budget: m.Budget, OwnerChecks: m.RequireHoldout, RequireEachFile: m.RequireEachFile}
	}
	if m.ChoosingOnAccount() {
		c := m.EvaluationChoice
		preview.Source = "Approved evaluation options"
		preview.Readings = c.Labels()
		preview.ReadingReserve = c.Readers[0].Price + c.Readers[1].Price
	}
	lead := "lead"
	if m.LocalModel != "" {
		lead = "device"
		preview.LocalCalls = DeviceCalls
	}
	preview.LeadStatus = "unpriced"
	for _, r := range preview.Routes {
		if r.Role != lead {
			continue
		}
		preview.LeadReserve = r.Price
		switch {
		case r.Price > m.Budget:
			preview.LeadStatus = "mission_budget"
		case r.Price > f.WorkspaceRemaining:
			preview.LeadStatus = "workspace_budget"
		case r.Review:
			preview.LeadStatus = "account_review"
		case r.RetryAt != nil:
			preview.LeadStatus = "account_wait"
		case r.ConcurrentLeft <= 0 || r.RequestsLeft <= 0 || r.TokensLeft < int64(r.Tokens):
			preview.LeadStatus = "account_limit"
		case f.Free < 1:
			preview.LeadStatus = "no_slot"
		case workers.Recent == 0:
			preview.LeadStatus = "no_checkin"
		default:
			preview.LeadStatus = "fits"
		}
		break
	}
	if m.WaitForOwner {
		preview.LeadStatus = "owner_input"
	}
	return t.failure
}
