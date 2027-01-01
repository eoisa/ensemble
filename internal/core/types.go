package core

import (
	"time"

	"github.com/eoisa/ensemble/internal/capacity"
	"github.com/eoisa/ensemble/internal/observed"
	"github.com/eoisa/ensemble/internal/project"
	"github.com/eoisa/ensemble/internal/workset"
)

const (
	DeviceModel       = "ensemble-qwen3-4b"
	DeviceCalls       = 96
	Local             = "local"
	Evaluation        = "evaluation"
	Connected         = "connected"
	Micro       int64 = 1_000_000
	MaxDepth          = 6
	MaxTurn           = 32
)

// RecordedDeviceModel recognizes both names found in saved trial evidence.
// Live requests and dispatch must always use DeviceModel.
func RecordedDeviceModel(model string) bool {
	return model == DeviceModel || model == "isa-qwen3-4b"
}

// DeviceBinding is a compatibility check for a local model profile and
// the operator's checker. It is not a user credential.
func DeviceBinding(checker string) string { return Digest([]byte(DeviceModel + "\n" + checker)) }

type Mission struct {
	ApplicationModel *ApplicationModel `json:"applicationModel,omitempty"`
	ApplicationCalls int               `json:"applicationCalls,omitempty"`
	// Capture the admission rule at creation. Later configuration changes
	// must not change the history of the original launch.
	SinglePilot      bool              `json:"singlePilot,omitempty"`
	Verifies         *DeliveryLink     `json:"verifies,omitempty"`
	EvaluationChoice *EvaluationChoice `json:"evaluationChoice,omitempty"`
	AssumptionID     string            `json:"assumptionId,omitempty"`
	PreviewID        string            `json:"previewId,omitempty"`

	// A separate delivery on the same approved source. No model context crosses this link.
	InvestigationOf *MissionRef `json:"investigationOf,omitempty"`

	WaitForOwner    bool                     `json:"waitForOwner,omitempty"`
	AssignFiles     bool                     `json:"assignFiles,omitempty"`
	RequireEachFile bool                     `json:"requireEachFile,omitempty"`
	RequireHoldout  bool                     `json:"requireHoldout,omitempty"`
	DetachedPair    bool                     `json:"detachedPair,omitempty"`
	SourceReview    string                   `json:"sourceReview,omitempty"`
	LastRecall      int                      `json:"lastRecall,omitempty"`
	RequireCheck    bool                     `json:"requireCheck,omitempty"`
	RepeatPost      string                   `json:"repeatPost,omitempty"`
	CrossCheck      *CrossCheck              `json:"crossCheck,omitempty"`
	Tools           []ToolGrant              `json:"tools,omitempty"`
	ScaleReview     *ScaleReview             `json:"scaleReview,omitempty"`
	Partial         *MatrixProgress          `json:"partial,omitempty"`
	MatrixRetries   int                      `json:"matrixRetries,omitempty"`
	RepairLimit     int                      `json:"repairLimit,omitempty"`
	Repairing       bool                     `json:"repairing,omitempty"`
	Repairs         []Correction             `json:"repairs,omitempty"`
	Helpers         []project.FunctionTarget `json:"helpers,omitempty"`
	Follow          []string                 `json:"follow,omitempty"`
	TeamOnly        bool                     `json:"teamOnly,omitempty"`
	ForumSeeded     bool                     `json:"forumSeeded,omitempty"`
	FullTopics      []string                 `json:"fullTopics,omitempty"`
	Corpus          *workset.Profile         `json:"corpus,omitempty"`
	Tally           *workset.Tally           `json:"tally,omitempty"`
	Checks          *project.CheckInfo       `json:"checks,omitempty"`
	Measurement     *capacity.Plan           `json:"measurement,omitempty"`
	Roles           []string                 `json:"roles,omitempty"`
	Editable        []string                 `json:"editable,omitempty"`
	LocalModel      string                   `json:"localModel,omitempty"`
	DeviceTurns     int                      `json:"deviceTurns,omitempty"`
	Deliverable     string                   `json:"deliverable,omitempty"`
	Candidate       string                   `json:"candidate,omitempty"`
	CheckOnly       string                   `json:"checkOnly,omitempty"`
	Providers       []string                 `json:"providers,omitempty"`
	Topic           string                   `json:"topic,omitempty"`
	Withheld        int                      `json:"withheldThrough,omitempty"`
	WithheldSeq     int64                    `json:"withheldSeq,omitempty"`
	Binding         string                   `json:"binding,omitempty"`
	ID              string                   `json:"id"`
	Owner           string                   `json:"owner"`
	Goal            string                   `json:"goal"`
	Mode            string                   `json:"mode"`
	Snapshot        string                   `json:"snapshot"`
	State           string                   `json:"state"`
	Revision        int                      `json:"revision"`
	Generation      int                      `json:"generation"`
	Slots           int                      `json:"slots"`
	LimitReset      bool                     `json:"limitReset,omitempty"`
	BaseBudget      int64                    `json:"baseBudget"`
	Budget          int64                    `json:"budget"`
	Held            int64                    `json:"held"`
	Spent           int64                    `json:"spent"`
	Forum           bool                     `json:"forum"`
	Publish         bool                     `json:"publish"`
	Context         []string                 `json:"context,omitempty"`
	Blocker         *Blocker                 `json:"blocker,omitempty"`
	Result          string                   `json:"result,omitempty"`
	Created         time.Time                `json:"created"`
	Updated         time.Time                `json:"updated"`
	Expires         time.Time                `json:"expires"`
}

func (m Mission) Terminal() bool {
	return m.State == "delivered" || m.State == "cancelled" || m.State == "failed" || m.State == "archived"
}

type Message struct {
	ObservationNote string      `json:"observationNote,omitempty"`
	Assumption      *Assumption `json:"assumption,omitempty"`
	Task            string      `json:"task,omitempty"`
	Attempt         string      `json:"attempt,omitempty"`
	Investigation   string      `json:"investigation,omitempty"`

	Blocker  *Blocker  `json:"blocker,omitempty"`
	AskedBy  string    `json:"askedBy,omitempty"`
	Since    string    `json:"since,omitempty"`
	Evidence []string  `json:"evidence,omitempty"`
	Revision int       `json:"revision"`
	ID       string    `json:"id"`
	Mission  string    `json:"mission"`
	Author   string    `json:"author"`
	Text     string    `json:"text"`
	At       time.Time `json:"at"`
	Kind     string    `json:"kind"`
}
type Grant struct {
	Target   string   `json:"target,omitempty"`
	Read     bool     `json:"read"`
	Plan     bool     `json:"plan"`
	Edit     bool     `json:"edit"`
	Forum    bool     `json:"forum"`
	Verify   bool     `json:"verify"`
	Delegate []string `json:"delegate,omitempty"`
}
type Task struct {
	PreviousTeam  string         `json:"previousTeam,omitempty"`
	Tool          string         `json:"tool,omitempty"`
	Partial       int            `json:"partial,omitempty"`
	DuplicateExit bool           `json:"duplicateExit,omitempty"`
	ObservedFirst bool           `json:"observedFirst,omitempty"`
	FollowedUp    bool           `json:"followedUp,omitempty"`
	Partition     *workset.Range `json:"partition,omitempty"`
	Pack          *workset.Entry `json:"pack,omitempty"`
	Tally         *workset.Tally `json:"tally,omitempty"`
	Divided       bool           `json:"divided,omitempty"`
	Needs         []Prerequisite `json:"needs,omitempty"`
	Enables       []string       `json:"enables,omitempty"`
	Record        string         `json:"record,omitempty"`
	Check         string         `json:"check,omitempty"`
	Reads         []ReadResult   `json:"reads,omitempty"`
	ID            string         `json:"id"`
	Mission       string         `json:"mission"`
	Parent        string         `json:"parent,omitempty"`
	Revision      int            `json:"revision"`
	Role          string         `json:"role"`
	Name          string         `json:"name"`
	Goal          string         `json:"goal"`
	Depth         int            `json:"depth"`
	Grant         Grant          `json:"grant"`
	State         string         `json:"state"`
	Provider      string         `json:"provider,omitempty"`
	Attempt       string         `json:"attempt,omitempty"`
	Epoch         int            `json:"epoch"`
	Turn          int            `json:"turn"`
	Failures      int            `json:"failures"`
	Until         time.Time      `json:"until"`
	ReadyAt       time.Time      `json:"readyAt"`
	Created       time.Time      `json:"created"`
	Output        string         `json:"output,omitempty"`
	History       []string       `json:"history,omitempty"`
	Artifact      string         `json:"artifact,omitempty"`
}

// Component records the precise earlier patch and assessment used in an
// assembly. Individual assessments do not authorize a combined release.
type Component struct {
	Patch   string `json:"patch"`
	Verdict string `json:"verdict"`
}

// CheckScores come from two executions of the same protected test suite.
// The planner can compare incomplete changes without parsing model prose.
type CheckScores struct {
	Baseline  int `json:"baseline"`
	Candidate int `json:"candidate"`
	Total     int `json:"total"`
}

func (c CheckScores) Valid(verified bool) bool {
	return c.Total > 0 && c.Total <= 100000 && c.Baseline >= 0 && c.Baseline <= c.Total && c.Candidate >= 0 && c.Candidate <= c.Total &&
		verified == (c.Candidate == c.Total && c.Baseline < c.Total)
}

type Artifact struct {
	Tool     *ToolProof        `json:"tool,omitempty"`
	Scores   *CheckScores      `json:"scores,omitempty"`
	Paths    []string          `json:"paths,omitempty"`
	Parts    []Component       `json:"parts,omitempty"`
	Proposal *ProposedCheck    `json:"proposedCheck,omitempty"`
	Baseline *project.Baseline `json:"baseline,omitempty"`
	ID       string            `json:"id"`
	Mission  string            `json:"mission"`
	Revision int               `json:"revision"`
	Task     string            `json:"task"`
	Author   string            `json:"author"`
	Kind     string            `json:"kind"`
	Title    string            `json:"title"`
	Body     string            `json:"body"`
	Edits    []project.Edit    `json:"edits,omitempty"`
	Hash     string            `json:"hash"`
	Base     string            `json:"base"`
	Verifies string            `json:"verifies,omitempty"`
	Passed   bool              `json:"passed,omitempty"`
	Created  time.Time         `json:"created"`
}
type Expense struct {
	Expired   bool      `json:"expired,omitempty"`
	Account   string    `json:"account,omitempty"`
	Tokens    int       `json:"tokens,omitempty"`
	Input     int       `json:"input,omitempty"`
	Output    int       `json:"output,omitempty"`
	ID        string    `json:"id"`
	Mission   string    `json:"mission"`
	Task      string    `json:"task"`
	Attempt   string    `json:"attempt"`
	Provider  string    `json:"provider"`
	State     string    `json:"state"`
	Reserved  int64     `json:"reserved"`
	Charged   int64     `json:"charged"`
	Reference string    `json:"reference,omitempty"`
	At        time.Time `json:"at"`
}
type Decision struct {
	ReviewThrough int       `json:"reviewThrough,omitempty"`
	Forecast      *Forecast `json:"forecast,omitempty"`
	ID            string    `json:"id"`
	Mission       string    `json:"mission"`
	Revision      int       `json:"revision"`
	Generation    int       `json:"generation"`
	Requester     string    `json:"requester"`
	Responder     string    `json:"responder,omitempty"`
	Kind          string    `json:"kind"`
	State         string    `json:"state"`
	Proposed      int64     `json:"proposed"`
	Rationale     string    `json:"rationale"`
	Digest        string    `json:"digest"`
	Expires       time.Time `json:"expires"`
}
type Effect struct {
	Holdout        *HoldoutReceipt `json:"holdout,omitempty"`
	Round          int             `json:"round,omitempty"`
	FailedChecks   []CheckFailure  `json:"failedChecks,omitempty"`
	DispatchDigest string          `json:"dispatchDigest,omitempty"`
	ID             string          `json:"id"`
	Mission        string          `json:"mission"`
	Revision       int             `json:"revision"`
	Target         string          `json:"target"`
	State          string          `json:"state"`
	Artifact       string          `json:"artifact"`
	Verdict        string          `json:"verdict"`
	Generation     int             `json:"generation"`
	Reference      string          `json:"reference,omitempty"`
	Head           string          `json:"head,omitempty"`
	Attempt        string          `json:"attempt,omitempty"`
	Until          time.Time       `json:"until"`
	Detail         string          `json:"detail,omitempty"`
}
type Detail struct {
	DeliveryChecks    []DeliveryCheck   `json:"deliveryChecks,omitempty"`
	CheckComparison   *CheckComparison  `json:"checkComparison,omitempty"`
	PlanOutcome       *PlanOutcome      `json:"planOutcome,omitempty"`
	WorkingAssumption *Message          `json:"workingAssumption,omitempty"`
	TopicNames        map[string]string `json:"topicNames,omitempty"`
	Counts            Counts            `json:"counts"`
	Next              map[string]string `json:"next"`
	Mission           Mission           `json:"mission"`
	Tasks             []Task            `json:"tasks"`
	Messages          []Message         `json:"messages"`
	Artifacts         []Artifact        `json:"artifacts"`
	Decisions         []Decision        `json:"decisions"`
	Expenses          []Expense         `json:"expenses"`
	Effects           []Effect          `json:"effects"`
	Events            []Event           `json:"events"`
}
type NewMission struct {
	ApplicationModel *ApplicationModel `json:"applicationModel,omitempty"`
	trial            *DeliveryLink
	AccountReadings  bool                 `json:"accountReadings,omitempty"`
	EvaluationOffers []EvaluationOffer    `json:"evaluationOffers,omitempty"`
	ChoiceBinding    string               `json:"-"`
	PreviewID        string               `json:"previewId,omitempty"`
	InvestigationOf  *MissionRef          `json:"investigationOf,omitempty"`
	WaitForOwner     bool                 `json:"waitForOwner,omitempty"`
	RequireEachFile  bool                 `json:"-"`
	RequireHoldout   bool                 `json:"-"`
	DetachedPair     bool                 `json:"-"`
	SourceReview     string               `json:"-"`
	RequireCheck     bool                 `json:"requireCheck,omitempty"`
	RepeatPost       string               `json:"repeatPost,omitempty"`
	ToolIDs          []string             `json:"tools,omitempty"`
	Tools            []ToolSpec           `json:"-"`
	ReviewSlots      int                  `json:"reviewSlots,omitempty"`
	ReviewLarge      bool                 `json:"reviewLarge,omitempty"`
	MatrixID         string               `json:"matrixId,omitempty"`
	MatrixLimits     workset.MatrixLimits `json:"-"`
	RepairLimit      int                  `json:"repairLimit,omitempty"`
	Follow           []string             `json:"follow,omitempty"`
	TeamOnly         bool                 `json:"teamOnly,omitempty"`
	EvaluationEngine string               `json:"-"`
	Evaluator        string               `json:"-"`
	Measurement      *capacity.Request    `json:"measurement,omitempty"`
	Roles            []string             `json:"-"`
	Editable         []string             `json:"-"`
	LocalModel       string               `json:"localModel,omitempty"`
	Deliverable      string               `json:"deliverable,omitempty"`
	Providers        []string             `json:"-"`
	Binding          string               `json:"-"`
	Goal             string               `json:"goal"`
	Mode             string               `json:"mode"`
	Snapshot         string               `json:"snapshot"`
	Budget           int64                `json:"budget"`
	Forum            bool                 `json:"forum"`
	Publish          bool                 `json:"publish"`
}
type Control struct {
	// CurrentOnly narrows a pause to a single live version. Manual
	// intervention can still interrupt work from a stale browser view.
	CurrentOnly bool   `json:"currentOnly,omitempty"`
	Action      string `json:"action"`
	Revision    int    `json:"revision"`
	Generation  int    `json:"generation"`
	Text        string `json:"text"`
	Proposed    int64  `json:"proposed"`
	OptIn       bool   `json:"optIn"`
}
type Response struct {
	Accept bool   `json:"accept"`
	Digest string `json:"digest"`
}
type Assignment struct {
	Name string `json:"name"`
	Role string `json:"role"`
	Goal string `json:"goal"`
}
type Action struct {
	Selection  string              `json:"selection,omitempty"`
	Assumption *Assumption         `json:"assumption,omitempty"`
	Tool       string              `json:"tool,omitempty"`
	Targets    map[string]string   `json:"targets,omitempty"`
	Parts      []string            `json:"parts,omitempty"`
	After      map[string][]string `json:"after,omitempty"`
	Offset     int                 `json:"offset,omitempty"`
	Query      string              `json:"query,omitempty"`
	Post       string              `json:"post,omitempty"`
	Category   string              `json:"category,omitempty"`
	Intent     string              `json:"intent,omitempty"`
	Kind       string              `json:"kind"`
	Text       string              `json:"text,omitempty"`
	Team       []Assignment        `json:"team,omitempty"`
	Path       string              `json:"path,omitempty"`
	Edits      []project.Edit      `json:"edits,omitempty"`
	Artifact   string              `json:"artifact,omitempty"`
	Thread     string              `json:"thread,omitempty"`
}
type Job struct {
	// Present only on a renewal. This is not a grade or part of the issued input.
	PageCases int             `json:"-"`
	Matrix    *workset.Matrix `json:"matrix,omitempty"`
	// Added by the trusted adapter at check-in only. It is not part of
	// the job originally issued to the worker or any model input.
	Request     *ModelRequest           `json:"-"`
	Checks      *project.FunctionChecks `json:"checks,omitempty"`
	Scope       Scope
	Mission     Mission
	Task        Task
	Children    []Task
	Snapshot    project.Snapshot
	Artifacts   []Artifact
	Posts       []Post
	Messages    []Message
	Reservation int64
}
type Outcome struct {
	Tool        *ToolResult         `json:"-"`
	Scores      *CheckScores        `json:"-"`
	Measure     string              `json:"-"`
	Grade       *workset.Grade      `json:"-"`
	Tests       [2]observed.Capture `json:"-"`
	Throttle    *Throttle           `json:"-"`
	Clock       observed.Sample
	Stream      observed.Capture
	Observation string
	Input       int
	Output      int
	Action      Action
	Charge      int64
	Reference   string
	Uncertain   bool
	Failure     string
	Retryable   bool
	Verified    bool
}
