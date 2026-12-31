package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/strictjson"
)

// A pool is a display number within one review. Never print account IDs,
// credential digests, environment names or raw provider response fields.
type ModelReview struct {
	Mode         string       `json:"mode"`
	Workspace    core.Scope   `json:"workspace"`
	ReviewSHA256 string       `json:"reviewSHA256"`
	Checks       []ModelCheck `json:"checks"`
	CheckedAt    *time.Time   `json:"checkedAt,omitempty"`
}

type ModelCheck struct {
	Pool        int            `json:"pool"`
	Provider    string         `json:"provider"`
	Model       string         `json:"model"`
	Requests    int            `json:"requestsPerMinute"`
	Tokens      int            `json:"tokensPerMinute"`
	Concurrency int            `json:"concurrency"`
	Uses        []modelUse     `json:"uses"`
	Metadata    *modelMetadata `json:"metadata,omitempty"`
}

type modelUse struct {
	Role         string `json:"role"`
	ReceiptModel string `json:"receiptModel"`
	MaxInput     int    `json:"maxInput"`
	MaxOutput    int    `json:"maxOutput"`
	MaxMicros    int64  `json:"maxMicros"`
}

type modelMetadata struct {
	ID                string     `json:"id"`
	ReceiptUnresolved bool       `json:"receiptUnresolved,omitempty"`
	Shutdown          string     `json:"shutdownDate,omitempty"`
	Lifecycle         string     `json:"lifecycle,omitempty"`
	RetiresAt         *time.Time `json:"retiresAt,omitempty"`
	MaxInput          int        `json:"maxInput,omitempty"`
	MaxOutput         int        `json:"maxOutput,omitempty"`
}

// ReviewModels is offline unless the caller presents the exact digest of
// the approved routes. It never submits inference or changes a reservation.
func ReviewModels(ctx context.Context, cfg *config.Config, scope core.Scope, pin string) (ModelReview, error) {
	return reviewModels(ctx, cfg, scope, pin, nil)
}

func reviewModels(ctx context.Context, cfg *config.Config, scope core.Scope, pin string, transport http.RoundTripper) (ModelReview, error) {
	var zero ModelReview
	if cfg == nil || cfg.Demo || !scope.Valid() || cfg.ValidateRoutes() != nil {
		return zero, errors.New("expected a connected deployment with valid model routes")
	}
	w := cfg.Workspace(scope)
	if w == nil || len(w.Routes) == 0 {
		return zero, errors.New("no model routes for this workspace")
	}
	// Include all configured roles, account identifiers, credential bindings,
	// rates and limits, including fields omitted from the operator summary.
	raw, err := json.Marshal([]any{"isa-model-review-v1", cfg.Origin, scope, w.Routes})
	if err != nil {
		return zero, errors.New("could not bind model review")
	}
	review := ModelReview{Mode: "offline", Workspace: scope, ReviewSHA256: core.Digest(raw)}
	if pin != "" && pin != review.ReviewSHA256 {
		return zero, errors.New("model review changed, check the routes again")
	}

	var roles []string
	for role := range w.Routes {
		roles = append(roles, role)
	}
	sort.Strings(roles)
	pools := map[string]int{}
	type lookup struct{ provider, model, digest string }
	seen := map[lookup]int{}
	var keys []string
	for _, role := range roles {
		r := w.Routes[role]
		pool := r.QuotaID()
		if pools[pool] == 0 {
			pools[pool] = len(pools) + 1
		}
		// Verify even a second reference to the same credential. A changed
		// or missing key on any role stops all contact, including earlier roles.
		var key string
		if pin != "" {
			key = os.Getenv(r.Secret)
			if !r.Matches(key) {
				return zero, fmt.Errorf("missing or unrecognized model credential for %s", role)
			}
		}
		id := lookup{r.Provider, r.Model, r.KeyDigest}
		i, ok := seen[id]
		if !ok {
			i = len(review.Checks)
			seen[id] = i
			review.Checks = append(review.Checks, ModelCheck{
				Pool: pools[pool], Provider: r.Provider, Model: r.Model, Requests: r.Requests, Tokens: r.Tokens, Concurrency: r.Concurrency,
			})
			keys = append(keys, key)
		}
		c := &review.Checks[i]
		c.Uses = append(c.Uses, modelUse{Role: role, ReceiptModel: expectedModel(r), MaxInput: r.MaxInput, MaxOutput: r.MaxOutput, MaxMicros: r.Quote().MaxCost})
	}
	if pin == "" {
		return review, nil
	}
	if transport == nil {
		transport = &http.Transport{DisableCompression: true}
	}
	client := &http.Client{Transport: transport, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	for i := range review.Checks {
		if ctx.Err() != nil {
			return zero, errors.New("model check interrupted")
		}
		c := &review.Checks[i]
		c.Metadata, err = lookupModel(ctx, client, *c, keys[i])
		if err != nil {
			return zero, fmt.Errorf("model check %d (%s): %w", i+1, c.Provider, err)
		}
	}
	if ctx.Err() != nil {
		return zero, errors.New("model check interrupted")
	}
	now := time.Now().UTC()
	review.CheckedAt = &now
	review.Mode = "metadata"
	return review, nil
}

func lookupModel(ctx context.Context, client *http.Client, check ModelCheck, key string) (*modelMetadata, error) {
	var url string
	switch check.Provider {
	case "openai":
		url = "https://api.openai.com/v1/models/"
	case "anthropic":
		url = "https://api.anthropic.com/v1/models/"
	default:
		return nil, errors.New("unknown provider")
	}
	// A validated model ID is a single non-dot path component.
	if !core.ValidID(check.Model) {
		return nil, errors.New("invalid model identifier")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url+check.Model, nil)
	if err != nil {
		return nil, errors.New("invalid model endpoint")
	}
	req.Header.Set("Accept", "application/json")
	setModelHeaders(req, check.Provider, key)
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("metadata request did not complete")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		// Never echo headers, HTTP status text or server error content.
		return nil, fmt.Errorf("metadata lookup returned HTTP %d", resp.StatusCode)
	}
	typ, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	const limit = 256 << 10
	if err != nil || typ != "application/json" || resp.ContentLength > limit {
		return nil, errors.New("unexpected model metadata format")
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(raw) > limit || resp.ContentLength >= 0 && int64(len(raw)) != resp.ContentLength || strictjson.Object(raw) != nil {
		return nil, errors.New("incomplete or ambiguous model metadata")
	}
	return parseModelMetadata(check, raw, time.Now().UTC())
}

func parseModelMetadata(check ModelCheck, raw []byte, now time.Time) (*modelMetadata, error) {
	var values map[string]json.RawMessage
	invalid := errors.New("missing or invalid model metadata fields")
	if json.Unmarshal(raw, &values) != nil {
		return nil, invalid
	}
	// An optional date with the wrong spelling must not look absent.
	for name := range values {
		if strings.EqualFold(name, "shutdown_date") && name != "shutdown_date" ||
			strings.EqualFold(name, "retires_at") && name != "retires_at" {
			return nil, invalid
		}
	}
	// Unknown fields are common. Require exact spellings for fields we use.
	read := func(name string, v any) bool {
		b, ok := values[name]
		return ok && string(b) != "null" && json.Unmarshal(b, v) == nil
	}
	meta := &modelMetadata{}
	if !read("id", &meta.ID) || !core.ValidID(meta.ID) {
		return nil, invalid
	}
	var kind string
	switch check.Provider {
	case "openai":
		if !read("object", &kind) || kind != "model" {
			return nil, invalid
		}
		if b, ok := values["shutdown_date"]; ok && string(b) != "null" {
			if !read("shutdown_date", &meta.Shutdown) {
				return nil, invalid
			}
			day, err := time.Parse(time.DateOnly, meta.Shutdown)
			if err != nil {
				return nil, invalid
			}
			if !day.After(now) {
				return nil, errors.New("model reached its announced shutdown date")
			}
		}
	case "anthropic":
		if !read("type", &kind) || kind != "model" || !read("lifecycle", &meta.Lifecycle) ||
			!read("max_input_tokens", &meta.MaxInput) || meta.MaxInput < 1 ||
			!read("max_tokens", &meta.MaxOutput) || meta.MaxOutput < 1 {
			return nil, invalid
		}
		switch meta.Lifecycle {
		case "active", "deprecated":
		case "retired":
			return nil, errors.New("model is retired")
		default:
			return nil, invalid
		}
		// The schedule is advisory. Lifecycle states whether retirement occurred.
		if b, ok := values["retires_at"]; ok && string(b) != "null" {
			var at time.Time
			if !read("retires_at", &at) || at.IsZero() {
				return nil, invalid
			}
			utc := at.UTC()
			meta.RetiresAt = &utc
		}
	default:
		return nil, invalid
	}
	for _, use := range check.Uses {
		if meta.ID != use.ReceiptModel {
			// The OpenAI model endpoint may identify only the requested
			// model. Do not treat this as proof of the usage receipt ID.
			if check.Provider != "openai" || meta.ID != check.Model {
				return nil, fmt.Errorf("advertised model differs from the expected receipt for %s", use.Role)
			}
			meta.ReceiptUnresolved = true
		}
		if check.Provider == "anthropic" && (use.MaxInput > meta.MaxInput || use.MaxOutput > meta.MaxOutput) {
			return nil, fmt.Errorf("token ceilings exceed advertised limits for %s", use.Role)
		}
	}
	return meta, nil
}
