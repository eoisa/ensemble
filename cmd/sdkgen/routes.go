// Command sdkgen produces the OpenAPI 3.1 document and the browser/Node
// operation map from the same wire types used in Ensemble's transactions.
package main

import (
	"github.com/eoisa/ensemble/internal/appmodel"
	"github.com/eoisa/ensemble/internal/core"
	"github.com/eoisa/ensemble/internal/httpapi"
	"github.com/eoisa/ensemble/internal/project"
	"github.com/eoisa/ensemble/internal/terminal"
	"github.com/eoisa/ensemble/internal/workset"
)

type Health struct {
	OK bool `json:"ok"`
}
type Identity struct {
	core.Principal
	Name      string `json:"name"`
	Role      string `json:"role"`
	Workspace string `json:"workspace"`
}
type Options struct {
	Demo     bool       `json:"demo"`
	Accounts []Identity `json:"accounts"`
	OIDC     bool       `json:"oidc"`
}
type Login struct {
	core.Principal
	Mission  string            `json:"mission,omitempty"`
	Terminal *terminal.Request `json:"terminal,omitempty"`
}
type LoginResult struct {
	Tenant   string `json:"tenant,omitempty"`
	Space    string `json:"space,omitempty"`
	User     string `json:"user,omitempty"`
	Location string `json:"location,omitempty"`
	Previous string `json:"previous,omitempty"`
}
type SessionInfo struct {
	Principal core.Principal `json:"principal"`
	Fresh     bool           `json:"fresh"`
	Tag       string         `json:"tag"`
}
type Destination struct {
	Snapshot    string   `json:"snapshot,omitempty"`
	Repository  string   `json:"repository"`
	Base        string   `json:"base"`
	Issue       int      `json:"issue"`
	Files       []string `json:"files,omitempty"`
	RepairLimit int      `json:"repairLimit"`
}
type Preview struct {
	core.LaunchPreview
	Destination *Destination `json:"destination,omitempty"`
}
type Overview struct {
	OpenIncidents        int                   `json:"openIncidents"`
	ClosedIncidents      int                   `json:"closedIncidents"`
	IncidentNext         string                `json:"incidentNext"`
	Now                  string                `json:"now"`
	ActiveReviews        int                   `json:"activeReviews"`
	ReviewNext           string                `json:"reviewNext"`
	Evaluator            bool                  `json:"evaluator"`
	EvaluationEngine     string                `json:"evaluationEngine"`
	DeliveryChecks       bool                  `json:"deliveryChecks"`
	DeliveryMatrixLimits *workset.MatrixLimits `json:"deliveryMatrixLimits"`
	AccountReadings      bool                  `json:"accountReadings"`
	Demo                 bool                  `json:"demo"`
	Device               bool                  `json:"device"`
	DeviceBinding        string                `json:"deviceBinding"`
	Tenant               string                `json:"tenant"`
	Workspace            core.Workspace        `json:"workspace"`
	Actor                core.Member           `json:"actor"`
	Members              []core.Member         `json:"members"`
	Tools                []core.ToolGrant      `json:"tools"`
	Attention            bool                  `json:"attention"`
	Missions             []core.Mission        `json:"missions"`
	Sources              []core.Source         `json:"sources"`
	Cursor               int64                 `json:"cursor"`
	Routes               map[string]string     `json:"routes"`
	Voice                bool                  `json:"voice"`
	Publishing           bool                  `json:"publishing"`
	Destination          *Destination          `json:"destination"`
	Verifiable           []string              `json:"verifiable"`
	PairedSource         string                `json:"pairedSource"`
	ProviderNotices      []core.ProviderNotice `json:"providerNotices"`
	Incidents            []core.Incident       `json:"incidents"`
	BoardHead            int64                 `json:"boardHead"`
	Reviews              []core.Review         `json:"reviews"`
}
type CorpusResult struct {
	core.Receipt
	Manifest workset.Manifest `json:"manifest"`
}
type LocalSolve struct {
	Goal    string `json:"goal"`
	SHA256  string `json:"sha256"`
	Binding string `json:"binding"`
	Source  []byte `json:"source"`
}
type Note struct {
	Reason string `json:"reason"`
}
type Remove struct {
	User     string `json:"user"`
	Revision int    `json:"revision"`
}
type GrantReview struct {
	Reviewer string `json:"reviewer"`
	Case     string `json:"case"`
}
type Report struct {
	Category string `json:"category"`
}
type VoiceOffer struct {
	ID  string `json:"id"`
	SDP string `json:"sdp,omitempty"`
}
type VoiceAnswer struct {
	SDP string `json:"sdp"`
}
type Analysis struct {
	Mission  string           `json:"mission"`
	Revision int              `json:"revision"`
	Items    []core.ToolAudit `json:"items"`
}
type Empty struct{}
type Route struct {
	Name, Path   string
	Body, Result any
	Query        string
}

const w = "/v1/workspaces/{space}/"
const m = "/v1/missions/{id}/"
const p = "/v1/posts/{id}/"
const i = "/v1/incidents/{id}/"
const th = "/v1/threads/{id}/"

var receipt = core.Receipt{}
var routes = []Route{
	{"health", "/healthz", nil, Health{}, ""},
	{"ready", "/readyz", nil, Health{}, ""},
	{"options", "/auth/options", nil, Options{}, ""},
	{"login", "/auth/login", Login{}, LoginResult{}, ""},
	{"session", "/auth/session", nil, SessionInfo{}, ""},
	{"confirm", "/auth/confirm", Empty{}, LoginResult{}, ""},
	{"callback", "/auth/callback", nil, nil, "code state iss"},
	{"logout", "/auth/logout", Empty{}, Health{}, ""},
	{"approveTerminal", "/auth/terminal/approve", terminal.Approval{}, terminal.Ticket{}, ""},
	{"exchangeTerminal", "/auth/terminal/exchange", terminal.Exchange{}, terminal.Session{}, ""},
	{"logoutTerminal", "/auth/terminal/logout", Empty{}, Health{}, ""},
	{"terminals", "/v1/terminals", nil, (*core.Tx).Terminals, ""},
	{"revokeTerminal", "/v1/terminals/{id}/revoke", Empty{}, receipt, ""},
	{"events", "/v1/events", nil, "", "after"},
	{"voice", "/v1/voice", VoiceOffer{}, VoiceAnswer{}, ""},
	{"endVoice", "/v1/voice/end", VoiceOffer{}, nil, ""},
	{"workflows", "/v1/workflows", nil, (*core.Tx).Workflows, "after"},
	{"workflow", "/v1/workflows/{id}", nil, core.Workflow{}, ""},
	{"createWorkflow", "/v1/workflows", core.WorkflowPlan{}, receipt, ""},
	{"workflowCommand", "/v1/workflows/{id}/commands", core.WorkflowCommand{}, receipt, ""},
	{"capabilities", "/v1/capabilities", nil, httpapi.Capabilities{}, ""},
	{"overview", "/v1/overview", nil, Overview{}, ""},
	{"tools", "/v1/tools", nil, []core.ToolGrant{}, ""},
	{"fleet", "/v1/fleet", nil, (*core.Tx).Fleet, "after"},
	{"outcomes", "/v1/outcomes", nil, (*core.Tx).ChangeOutcomes, ""},
	{"workspaceOutcomes", "/v1/workspace-outcomes", nil, (*core.Tx).WorkspaceOutcomes, "window until"},
	{"attention", "/v1/attention", nil, (*core.Tx).Attention, "kind after"},
	{"mission", "/v1/missions/{id}", nil, (*core.Tx).Detail, ""},
	{"forecast", m + "forecast", nil, (*core.Tx).Forecast, ""},
	{"pilotRecord", m + "pilot-record", nil, (*core.Tx).PilotRecord, ""},
	{"githubRecord", m + "github-record", nil, (*core.Tx).GitHubRecord, ""},
	{"pace", m + "pace", nil, (*core.Tx).MatrixPace, "pools"},
	{"accountUsage", m + "account-usage", nil, (*core.Tx).AccountUsage, ""},
	{"forumTraffic", m + "forum-traffic", nil, (*core.Tx).ForumTraffic, ""},
	{"analysis", m + "analysis", nil, Analysis{}, ""},
	{"recall", m + "recall", nil, (*core.Tx).Recall, "after generation export"},
	{"executors", m + "executors", nil, (*core.Tx).Executors, "after"},
	{"mismatches", m + "mismatches", nil, (*core.Tx).Mismatches, "after"},
	{"activity", m + "activity", nil, (*core.Tx).Activity, "window trace"},
	{"intervals", m + "intervals", nil, (*core.Tx).Intervals, "after window"},
	{"patch", m + "patch", nil, (*core.Tx).SelectedPatch, "stamp"},
	{"tasks", m + "tasks", nil, (*core.Tx).Tasks, "after state"},
	{"expenses", m + "expenses", nil, (*core.Tx).Expenses, "after"},
	{"messages", m + "messages", nil, (*core.Tx).Conversation, "after"},
	{"artifacts", m + "artifacts", nil, (*core.Tx).Evidence, "after"},
	{"artifact", m + "artifacts/{artifact}", nil, (*core.Tx).ArtifactFor, ""},
	{"attemptInputs", "/v1/attempts/{id}/inputs", nil, (*core.Tx).Inputs, ""},
	{"audit", "/v1/audit", nil, (*core.Tx).AuditPreview, "after mission latest"},
	{"history", w + "history", core.HistoryQuery{}, (*core.Tx).History, ""},
	{"delivery", w + "delivery", core.DeliveryQuery{}, (*core.Tx).Delivery, ""},
	{"modelResponse", w + "model-response", core.ResponseQuery{}, (*core.Tx).ResponseTrace, ""},
	{"forum", w + "forum", core.ForumQuery{}, (*core.Tx).Forum, ""},
	{"threadReaders", w + "thread-readers", core.ReaderQuery{}, (*core.Tx).ThreadReaders, ""},
	{"threadInspections", w + "thread-inspections", core.InspectionQuery{}, (*core.Tx).ThreadInspections, ""},
	{"inspectionLog", w + "inspection-log", core.InspectionLogQuery{}, (*core.Tx).InspectionLog, ""},
	{"inspectionRecord", w + "inspection-record", core.InspectionRecordQuery{}, (*core.Tx).InspectionRecord, ""},
	{"claim", w + "claim", core.ClaimQuery{}, (*core.Tx).Claim, ""},
	{"answerPost", p + "answer", core.Disposition{}, receipt, ""},
	{"threads", w + "threads", nil, (*core.Tx).Board, "q"},
	{"reviewProvider", w + "provider-review", core.ProviderReview{}, receipt, ""},
	{"freeze", w + "freeze", core.SafetyChange{}, receipt, ""},
	{"retirement", w + "retirement", nil, (*core.Tx).Retirement, ""},
	{"changeRetirement", w + "retirement", core.RetirementChange{}, receipt, ""},
	{"reopen", w + "reopen", core.SafetyChange{}, receipt, ""},
	{"memberAccess", "/v1/members/{id}/access", core.SafetyChange{}, receipt, ""},
	{"importCorpus", w + "corpora", "", CorpusResult{}, ""},
	{"deliveryChecks", m + "delivery-checks", "", CorpusResult{}, ""},
	{"localSolve", w + "local-solves", LocalSolve{}, receipt, ""},
	{"importSnapshot", w + "snapshots", project.Submission{}, receipt, ""},
	{"previewMission", w + "mission-preview", core.NewMission{}, Preview{}, ""},
	{"createMission", w + "missions", core.NewMission{}, receipt, ""},
	{"ask", m + "questions", core.Question{}, receipt, ""},
	{"claimApplicationTurn", m + "application/claim", appmodel.ClaimApplicationTurn{}, appmodel.ApplicationPoll{}, ""},
	{"completeApplicationTurn", m + "application/result", appmodel.ApplicationResult{}, Health{}, ""},
	{"command", m + "commands", core.Control{}, receipt, ""},
	{"respond", "/v1/decisions/{id}/responses", core.Response{}, receipt, ""},
	{"createThread", w + "threads", core.NewThread{}, receipt, ""},
	{"proposeRelease", p + "releases", core.NewRelease{}, receipt, ""},
	{"decideRelease", "/v1/releases/{id}/responses", core.Response{}, receipt, ""},
	{"post", th + "posts", core.NewPost{}, receipt, ""},
	{"participation", th + "agents", core.AgentParticipation{}, receipt, ""},
	{"removeMember", th + "remove", Remove{}, receipt, ""},
	{"grantReview", th + "reviews", GrantReview{}, receipt, ""},
	{"revokeReview", "/v1/reviews/{id}/revoke", Note{}, receipt, ""},
	{"promote", p + "promote", Note{}, receipt, ""},
	{"report", p + "report", Report{}, receipt, ""},
	{"hold", p + "hold", Note{}, receipt, ""},
	{"incidents", "/v1/incidents", nil, (*core.Tx).Cases, "state after"},
	{"forumReview", "/v1/forum-review", nil, (*core.Tx).ForumReview, ""},
	{"reviewForumSample", "/v1/forum-review", core.ForumSampleAction{}, receipt, ""},
	{"reviews", "/v1/reviews", nil, (*core.Tx).ReviewAccess, "after"},
	{"incidentMissions", i + "missions", nil, (*core.Tx).IncidentMissions, "after"},
	{"incidentSource", i + "source", nil, (*core.Tx).InspectIncident, ""},
	{"incidentImpact", i + "impact", nil, (*core.Tx).InspectImpact, "after"},
	{"impactDeliveries", i + "impact/{mission}/{revision}", nil, (*core.Tx).ImpactDeliveries, "after"},
	{"resolveIncident", i + "resolve", Note{}, receipt, ""},
	{"expenseReview", m + "expense-review", nil, (*core.Tx).ExpenseReview, ""},
	{"acceptExpenses", m + "expense-review", core.ExpenseAcceptance{}, receipt, ""},
	{"reconcileExpense", "/v1/expenses/{id}/reconcile", Note{}, receipt, ""},
	{"reconcileEffect", "/v1/effects/{id}/reconcile", Empty{}, receipt, ""},
}
