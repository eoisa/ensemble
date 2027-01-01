package core

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// ExcerptSuffix follows a shortened post in both local and hosted requests.
const ExcerptSuffix = "… [truncated]"

// ModelRequest is computed after all size limits, immediately before the
// trusted adapter requests dispatch approval. Source bytes refer to the
// unescaped UTF-8 prefix, excluding any truncation marker.
type ModelRequest struct {
	Repairs      []RepairInput      `json:"repairs,omitempty"`
	Observations []ObservationInput `json:"observations,omitempty"`
	Tools        []ToolRead         `json:"tools,omitempty"`
	Digest       string             `json:"digest"`
	Bytes        int                `json:"bytes"`
	// nil means a legacy adapter, [] means a measured empty set.
	Measurements []MeasurementInput `json:"measurements"`
	Files        []FileRange        `json:"files"`
	Forum        []PostRange        `json:"forum"`
}

type PostRange struct {
	ID    string `json:"id"`
	Bytes int    `json:"bytes"`
	Total int    `json:"total"`
}

type DispatchGate func(*ModelRequest) error

var bodyDigest = regexp.MustCompile("^[0-9a-f]{64}$")

func (r ModelRequest) valid(j Job, in Exposure) bool {
	provider, _, _ := strings.Cut(j.Task.Provider, "/")
	live := (j.Mission.Mode == Connected || j.Mission.ChoosingOnAccount()) && (provider == "openai" || provider == "anthropic")
	if j.Mission.ApplicationModel != nil {
		q, err := j.Mission.ApplicationQuote(j.Task.Role)
		live = err == nil && j.Task.Provider == q.Provider
	}
	device := (j.Mission.Mode == Local && j.Mission.LocalModel == DeviceModel || j.Mission.ChoosingEvaluation() && !j.Mission.ChoosingOnAccount()) && j.Task.Provider == "local/"+DeviceModel
	if (!live && !device) || j.Task.Role == "tool" || j.Task.Role == "verifier" || j.Checks != nil ||
		!bodyDigest.MatchString(r.Digest) || r.Bytes < 1 || r.Bytes > 2000000 || r.Forum == nil ||
		len(r.Forum) > 32 || len(r.Forum) > len(in.Direct) {
		return false
	}
	seen := make(map[string]bool, len(r.Forum))
	size, ok := r.validFiles(j, in)
	if !ok {
		return false
	}
	measured, ok := r.validMeasurements(j, in)
	if !ok {
		return false
	}
	size += measured
	observed, ok := r.validObservations(j, in)
	if !ok {
		return false
	}
	size += observed
	repairs, ok := r.validRepairs(j, in)
	if !ok {
		return false
	}
	size += repairs
	counts, ok := r.validTools(j, in)
	if !ok {
		return false
	}
	size += counts
	for _, part := range r.Forum {
		if !j.Task.Grant.Forum || j.Task.Role == "reviewer" || seen[part.ID] || !slices.Contains(in.Direct, part.ID) {
			return false
		}
		seen[part.ID] = true
		i := slices.IndexFunc(j.Posts, func(p Post) bool { return p.ID == part.ID })
		if i < 0 || j.Posts[i].Held || part.Bytes <= 0 || part.Total != len(j.Posts[i].Text) || part.Bytes > part.Total ||
			!utf8.ValidString(j.Posts[i].Text[:part.Bytes]) {
			return false
		}
		size += part.Bytes
	}
	return size <= r.Bytes
}

// This runs in the same transaction as the single-use provider start. Any
// conflict rolls back the entire group, including other workers' starts.
func (t *Tx) sealRequests(jobs []Job, selected []leaseRow) error {
	type entry struct {
		Attempt string       `json:"attempt"`
		Record  ModelRequest `json:"record"`
	}
	var rows []entry
	for i, j := range jobs {
		if j.Request == nil {
			// A registered deployment always uses a sealing adapter. Unbound stores
			// also support the isolated queue, billing and fault-injection drills.
			if j.Mission.ChoosingEvaluation() || t.binding != "" && j.Task.Role != "tool" && j.Task.Role != "verifier" && (j.Mission.Mode == Connected || j.Mission.LocalModel != "") {
				return ErrInvalid
			}
			continue
		}
		if !j.Request.valid(j, selected[i].input) {
			return ErrInvalid
		}
		rows = append(rows, entry{j.Task.Attempt, *j.Request})
	}
	if len(rows) == 0 {
		return nil
	}
	var count int
	if !t.read(`WITH saved AS (
   INSERT INTO ensemble.model_requests(tenant,space,id,approved_at,data)
   SELECT $1,$2,value->>'attempt',$3,value->'record' FROM jsonb_array_elements($4::jsonb)
   ON CONFLICT DO NOTHING RETURNING 1)
   SELECT count(*) FROM saved`, &count, t.Tenant, t.Space, t.Now, rows) {
		return t.failure
	}
	if count != len(rows) {
		return ErrStale
	}
	return nil
}
