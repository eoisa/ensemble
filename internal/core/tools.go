package core

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/eoisa/ensemble/internal/project"
)

const (
	MaxTools      = 4
	ToolAttempts  = 3
	ToolSeconds   = 6
	ToolMemoryMiB = 64
)

var toolKey = regexp.MustCompile("^[a-z][a-z0-9_]{0,31}$")

// ToolSpec is the public capability. A filesystem path to the executable
// exists only in deployment configuration. Source is the hash of the full
// original files map, so a rebound snapshot ID cannot silently change inputs.
type ToolSpec struct {
	Key      string   `json:"key"`
	Purpose  string   `json:"purpose"`
	Snapshot string   `json:"snapshot"`
	Source   string   `json:"source"`
	Module   string   `json:"sha256"`
	Roles    []string `json:"roles"`
	Files    []string `json:"files"`
	Fields   []string `json:"fields"`
}

func (s ToolSpec) Digest() string {
	return fingerprint(struct {
		ABI                    string
		Attempts, Seconds, MiB int
		Spec                   ToolSpec
	}{"ensemble.counts.v1", ToolAttempts, ToolSeconds, ToolMemoryMiB, s})
}

func validToolList(values []string, limit int, test func(string) bool) bool {
	if len(values) < 1 || len(values) > limit {
		return false
	}
	for i, v := range values {
		if !test(v) || slices.Contains(values[:i], v) {
			return false
		}
	}
	return true
}

func (s ToolSpec) Valid() bool {
	return toolKey.MatchString(s.Key) && validText(s.Purpose, 160) && !strings.ContainsAny(s.Purpose, "\r\n\t") &&
		ValidID(s.Snapshot) && bodyDigest.MatchString(s.Source) && bodyDigest.MatchString(s.Module) &&
		validToolList(s.Roles, 4, func(role string) bool {
			switch role {
			case "lead", "coordinator", "analyst", "researcher":
				return true
			}
			return false
		}) && validToolList(s.Files, 8, project.Path) && validToolList(s.Fields, 16, toolKey.MatchString)
}

// Project supplies only named inputs. No brief, Git metadata, sibling
// conclusions, posts, expected answers or environment reach the program.
func (s ToolSpec) Project(full project.Snapshot) (project.Snapshot, error) {
	if !s.Valid() || s.Snapshot != full.ID || full.Validate() != nil || s.Source != full.Hash() {
		return project.Snapshot{}, ErrDenied
	}
	files := make(map[string]string, len(s.Files))
	for _, path := range s.Files {
		body, ok := full.Files[path]
		if !ok {
			return project.Snapshot{}, ErrDenied
		}
		files[path] = body
	}
	return project.Snapshot{ID: s.Snapshot, Files: files}, nil
}

type ToolGrant struct {
	ToolSpec
	ID            string `json:"id"`
	Input         string `json:"input,omitempty"`
	Revision      int    `json:"revision,omitempty"`
	RequestedBy   string `json:"requestedBy,omitempty"`
	RequesterRole string `json:"requesterRole,omitempty"`
	Parent        string `json:"parent,omitempty"`
	Task          string `json:"task,omitempty"`
	Attempts      int    `json:"attempts,omitempty"`
	Result        string `json:"result,omitempty"`
}

type ToolResult struct {
	ID     string  `json:"id"`
	Input  string  `json:"input"`
	Values []int64 `json:"values"`
}

type ToolProof struct {
	ToolResult
	ToolSpec
	RequestedBy   string `json:"requestedBy"`
	RequesterRole string `json:"requesterRole"`
	Parent        string `json:"parent"`
	Attempt       int    `json:"attempt"`
}

func (s ToolSpec) Format(result ToolResult) (string, error) {
	if !s.Valid() || result.ID != s.Digest() || !bodyDigest.MatchString(result.Input) || len(result.Values) != len(s.Fields) {
		return "", ErrDenied
	}
	pairs := make([]string, len(s.Fields))
	for i, k := range s.Fields {
		v := result.Values[i]
		if v < 0 || v > 1_000_000_000 {
			return "", ErrDenied
		}
		pairs[i] = fmt.Sprintf("%s=%d", k, v)
	}
	return s.Key + " · " + strings.Join(pairs, ", "), nil
}

func (in NewMission) authorizeTools(t *Tx, full project.Snapshot) ([]ToolGrant, error) {
	if len(in.Tools) == 0 && len(in.ToolIDs) == 0 {
		return nil, nil
	}
	if len(in.Tools) != len(in.ToolIDs) || len(in.Tools) > MaxTools || !t.Actor.Admin() || in.Binding == "" ||
		!(in.Mode == Connected || in.Mode == Local && in.LocalModel == DeviceModel) {
		return nil, ErrDenied
	}
	result := make([]ToolGrant, len(in.Tools))
	for i, s := range in.Tools {
		projection, err := s.Project(full)
		if err != nil || s.Digest() != in.ToolIDs[i] || slices.ContainsFunc(result[:i], func(g ToolGrant) bool { return g.Key == s.Key }) {
			return nil, ErrDenied
		}
		if in.Mode == Connected && !slices.ContainsFunc(s.Roles, func(role string) bool { return slices.Contains(in.Roles, role) }) {
			return nil, ErrDenied
		}
		result[i] = ToolGrant{ToolSpec: s, ID: in.ToolIDs[i], Input: projection.Hash()}
	}
	return result, nil
}

func (m Mission) canInvoke(x Task, g ToolGrant) bool {
	return !x.FirstObservation(m) && x.Grant.Read && x.ID != "" && x.Mission == m.ID && x.Revision == m.Revision && x.Depth < MaxDepth &&
		(m.LocalModel == "" || x.Depth < 4) && slices.Contains(g.Roles, x.Role) && g.Attempts < ToolAttempts && g.Revision != m.Revision
}

func (m Mission) AvailableTools(x Task) []ToolSpec {
	var tools []ToolSpec
	for _, g := range m.Tools {
		if m.canInvoke(x, g) {
			tools = append(tools, g.ToolSpec)
		}
	}
	return tools
}

func (t *Tx) invoke(m *Mission, x *Task, a Action) error {
	if fingerprint(a) != fingerprint(Action{Kind: "invoke", Tool: a.Tool}) {
		return ErrInvalid
	}
	for i := range m.Tools {
		g := &m.Tools[i]
		if a.Tool != g.Key {
			continue
		}
		if g.Revision == m.Revision && slices.Contains(g.Roles, x.Role) {
			return invalid("the tool was already requested on this revision. Use the existing evidence when ready")
		}
		if !m.canInvoke(*x, *g) || !g.Valid() || g.Digest() != g.ID || !ValidID(x.Attempt) || m.LocalModel != "" && t.counts(*m).Total >= 48 {
			return ErrDenied
		}
		child := Task{ID: ID("task"), Mission: m.ID, Parent: x.ID, Revision: m.Revision, Role: "tool", Tool: g.ID,
			Name: "Analysis · " + g.Key, Goal: g.Purpose, Depth: x.Depth + 1, State: "ready", Created: t.Now, ReadyAt: t.Now}
		g.Revision, g.Parent, g.RequestedBy, g.RequesterRole, g.Task, g.Result = m.Revision, x.ID, x.Attempt, x.Role, child.ID, ""
		x.State = "waiting"
		t.putTask(&child)
		t.record(Event{Actor: x.Attempt, Subject: child.ID, Mission: m.ID, Kind: "tool.requested", Detail: g.Key + " · " + g.ID})
		return nil
	}
	return ErrDenied
}

// Tool calls are separate children appointed by the runtime. They do
// not inherit any of the requesting agent's capabilities.
func (m Mission) toolIndex(x Task) int {
	if x.Role != "tool" || x.Tool == "" || x.Mission != m.ID || x.Revision != m.Revision || x.Parent == "" ||
		x.Pack != nil || x.Partition != nil || len(x.Needs)+len(x.Enables) != 0 || fingerprint(x.Grant) != fingerprint(Grant{}) {
		return -1
	}
	for i, g := range m.Tools {
		if g.Revision == m.Revision && g.ID == x.Tool && g.Task == x.ID && g.Parent == x.Parent && g.Result == "" && g.Snapshot == m.Snapshot &&
			bodyDigest.MatchString(g.Input) && g.Attempts >= 0 && g.Attempts <= ToolAttempts && g.Valid() && g.ID == g.Digest() && slices.Contains(g.Roles, g.RequesterRole) && ValidID(g.RequestedBy) {
			return i
		}
	}
	return -1
}

func (m Mission) validToolParent(x, parent Task) bool {
	idx := m.toolIndex(x)
	return idx >= 0 && m.Tools[idx].RequestedBy == parent.Attempt && m.Tools[idx].RequesterRole == parent.Role && parent.Grant.Read
}

func (m Mission) ToolQuote(x Task) (Quote, error) {
	i := m.toolIndex(x)
	if i < 0 {
		return Quote{}, ErrDenied
	}
	return Quote{Provider: "local/wasi-tool-" + m.Tools[i].Key}, nil
}

func (j Job) ToolInput(spec ToolSpec) ([]byte, error) {
	i := j.Mission.toolIndex(j.Task)
	if i < 0 || j.Mission.Tools[i].Input != j.Snapshot.Hash() || j.Mission.Tools[i].Attempts < 1 || j.Task.Tool != spec.Digest() || j.Snapshot.ID != spec.Snapshot ||
		j.Snapshot.Brief != "" || j.Snapshot.Name != "" || j.Snapshot.Base != "" || len(j.Snapshot.Files) != len(spec.Files) ||
		j.Checks != nil || j.Matrix != nil || j.Request != nil || len(j.Posts)+len(j.Artifacts)+len(j.Children)+len(j.Messages) != 0 ||
		j.Reservation != 0 {
		return nil, ErrDenied
	}
	for _, p := range spec.Files {
		if body, ok := j.Snapshot.Files[p]; !ok || !project.SafeText(body, 128<<10) {
			return nil, ErrDenied
		}
	}
	return json.Marshal(j.Snapshot.Files)
}

func (t *Tx) finishTool(m *Mission, x *Task, out Outcome) error {
	i := m.toolIndex(*x)
	if i < 0 || out.Tool == nil || fingerprint(out.Action) != fingerprint(Action{Kind: "counts"}) || out.Verified || out.Scores != nil ||
		out.Grade != nil || out.Measure != "" || out.Charge != 0 || out.Input != 0 || out.Output != 0 || out.Reference != "" || out.Throttle != nil ||
		!out.Stream.Empty() || !out.Tests[0].Empty() || !out.Tests[1].Empty() {
		return ErrDenied
	}
	g := &m.Tools[i]
	q, err := m.ToolQuote(*x)
	if err != nil || q.Provider != x.Provider || g.Attempts < 1 {
		return ErrDenied
	}
	full, err := t.Snapshot(m.Snapshot)
	if err != nil {
		return err
	}
	projection, err := g.Project(full)
	if err != nil || out.Tool.Input != g.Input || out.Tool.Input != projection.Hash() {
		return ErrDenied
	}
	body, err := g.Format(*out.Tool)
	if err != nil {
		return err
	}
	original, ok := t.repeatSource(*m, *x)
	if !ok || original.Tool != nil && original.Tool.Input != g.Input {
		return ErrDenied
	}
	proof := &ToolProof{ToolResult: *out.Tool, ToolSpec: g.ToolSpec, RequestedBy: g.RequestedBy, RequesterRole: g.RequesterRole, Parent: g.Parent, Attempt: g.Attempts}
	record := t.artifact(*m, *x, Artifact{Kind: "tool", Title: x.Name, Body: body, Tool: proof, Hash: proof.ID, Base: proof.Source})
	g.Result = record.ID
	x.Artifact = record.ID
	t.accept(*m, x, body)
	if original.Tool != nil {
		t.finishRepeat(m, *x, record, original)
	}
	return nil
}

func cloneTools(tools []ToolGrant) []ToolGrant {
	copy := slices.Clone(tools)
	for i := range copy {
		g := &copy[i]
		g.Fields = slices.Clone(g.Fields)
		g.Files = slices.Clone(g.Files)
		g.Roles = slices.Clone(g.Roles)
	}
	return copy
}
