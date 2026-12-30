package providers

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/strictjson"
)

// A 429 can mean either a temporary rate limit or an exhausted billing
// account. Interpret only documented machine-readable fields. Never retain
// response text, which could contain account IDs or submitted material.
func limitResponse(provider string, r *http.Response) core.Outcome {
	var problem struct {
		Error struct {
			Code    string `json:"code"`
			Type    string `json:"type"`
			Details struct {
				Code string `json:"error_code"`
			} `json:"details"`
		} `json:"error"`
	}
	var limit core.Throttle
	data, err := io.ReadAll(io.LimitReader(r.Body, (64<<10)+1))
	if err == nil && len(data) <= 64<<10 && strictjson.Object(data) == nil && json.Unmarshal(data, &problem) == nil {
		e := problem.Error
		if provider == "openai" {
			switch e.Code {
			case "billing_not_active", "credit_balance_exhausted", "api_key_spend_limit_exceeded", "project_spend_limit_exceeded", "organization_spend_limit_exceeded", "organization_usage_limit_exceeded", "insufficient_quota":
				limit.Billing = true
			case "slow_down":
				limit.Delay = 30 * time.Second
			}
			if e.Type == "insufficient_quota" {
				limit.Billing = true
			}
		} else if provider == "anthropic" && e.Details.Code == "enforced_spend_limit_reached" {
			limit.Billing = true
		}
	}
	for _, raw := range r.Header.Values("Retry-After") {
		value := strings.TrimSpace(raw)
		if value == "" {
			continue
		}
		if strings.Trim(value, "0123456789") == "" {
			seconds, err := strconv.ParseUint(value, 10, 64)
			if err != nil || seconds > uint64((time.Duration(1<<63-1))/time.Second) {
				limit.DelayUnknown = true
			} else {
				limit.Delay = max(limit.Delay, time.Duration(seconds)*time.Second)
			}
		} else if after, err := http.ParseTime(value); err == nil {
			if after.After(limit.After) {
				limit.After = after.UTC()
			}
		}
	}
	if limit.Billing || limit.DelayUnknown {
		return core.Outcome{Failure: "The model account needs administrator review before use.", Throttle: &limit}
	}
	return core.Outcome{Failure: "Provider rate limit reached", Retryable: true, Throttle: &limit}
}
