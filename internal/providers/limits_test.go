package providers

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestLimitResponse(t *testing.T) {
	for _, test := range []struct {
		provider, body string
		billing        bool
	}{
		{"openai", `{"error":{"code":"organization_usage_limit_exceeded"}}`, true},
		{"openai", `{"error":{"code":"project_spend_limit_exceeded"}}`, true},
		{"openai", `{"error":{"code":"credit_balance_exhausted"}}`, true},
		{"openai", `{"error":{"type":"insufficient_quota"}}`, true},
		{"openai", `{"error":{"code":"rate_limit_exceeded","message":"credit_balance_exhausted"}}`, false},
		{"anthropic", `{"error":{"type":"rate_limit_error","details":{"error_code":"enforced_spend_limit_reached"}}}`, true},
		{"anthropic", `{"error":{"type":"rate_limit_error","message":"credit_balance_exhausted"}}`, false},
		{"anthropic", "<html>", false},
	} {
		out := limitResponse(test.provider, &http.Response{Header: http.Header{"Retry-After": {"241"}}, Body: io.NopCloser(strings.NewReader(test.body))})
		if out.Failure == "" || out.Throttle == nil || out.Throttle.Delay != 241*time.Second || out.Throttle.Billing != test.billing || out.Retryable == test.billing || out.Uncertain || strings.Contains(out.Failure, "credit_balance") {
			t.Fatal(test, out)
		}
	}
	deadline := time.Now().UTC().Truncate(time.Second).Add(time.Minute)
	out := limitResponse("openai", &http.Response{Header: http.Header{"Retry-After": {"-3", "8", deadline.Format(http.TimeFormat), "1.5", "3"}}, Body: io.NopCloser(strings.NewReader(`{"error":{"code":"slow_down"}}`))})
	if !out.Throttle.After.Equal(deadline) || out.Throttle.Delay != 30*time.Second {
		t.Fatal(out.Throttle)
	}
	out = limitResponse("openai", &http.Response{Header: http.Header{"Retry-After": {strings.Repeat("9", 35)}}, Body: io.NopCloser(strings.NewReader(fmt.Sprintf(`{"error":{"message":"%s"}}`, strings.Repeat("x", 70000))))})
	if !out.Throttle.DelayUnknown || out.Retryable || len(out.Failure) > 120 {
		t.Fatal("unrepresentable delay must require review")
	}
}
