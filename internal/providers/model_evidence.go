package providers

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"time"

	"github.com/eoisa/isa-harness/internal/config"
	"github.com/eoisa/isa-harness/internal/core"
)

// CheckModelEvidence rebuilds the approved role map without reading a
// credential or contacting a model. Reuse the provider-specific validator
// for the normalized metadata the operator previously retained. Keep alias
// uncertainty visible to the operator until actual receipts arrive.
func CheckModelEvidence(ctx context.Context, cfg *config.Config, scope core.Scope, evidence ModelReview, at time.Time) error {
	plan, err := ReviewModels(ctx, cfg, scope, "")
	bad := errors.New("expected prior model metadata matching every approved role and receipt model")
	if err != nil || evidence.Mode != "metadata" || evidence.CheckedAt == nil || evidence.CheckedAt.IsZero() ||
		evidence.CheckedAt.After(at) || len(evidence.Checks) != len(plan.Checks) {
		return bad
	}
	for i, c := range evidence.Checks {
		m := c.Metadata
		if m == nil {
			return bad
		}
		record := map[string]any{"id": m.ID}
		switch c.Provider {
		case "openai":
			record["object"] = "model"
			if m.Shutdown != "" {
				record["shutdown_date"] = m.Shutdown
			}
		case "anthropic":
			record["type"], record["lifecycle"] = "model", m.Lifecycle
			record["max_input_tokens"], record["max_tokens"] = m.MaxInput, m.MaxOutput
			if m.RetiresAt != nil {
				record["retires_at"] = m.RetiresAt
			}
		default:
			return bad
		}
		raw, err := json.Marshal(record)
		if err != nil {
			return bad
		}
		meta, err := parseModelMetadata(plan.Checks[i], raw, at)
		if err != nil {
			return bad
		}
		plan.Checks[i].Metadata = meta
	}
	plan.Mode, plan.CheckedAt = "metadata", evidence.CheckedAt
	if !reflect.DeepEqual(plan, evidence) {
		return bad
	}
	return nil
}
