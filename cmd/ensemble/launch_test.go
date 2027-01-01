package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/eoisa/ensemble/internal/core"
)

func TestPreviewCLI(t *testing.T) {
	digest := strings.Repeat("3a", 32)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in core.NewMission
		i := calls.Add(1)
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || r.Method != "POST" || in.Mode != core.Local || in.LocalModel != core.DeviceModel || in.Goal != "Improve signup" || in.Deliverable != "change" || !in.TeamOnly || !in.Forum {
			t.Error("wrong body", err)
		}
		switch i {
		case 1:
			if r.URL.Path != "/v1/workspaces/product/mission-preview" || in.PreviewID != "" {
				t.Error("wrong preview")
			}
		case 2:
			if r.URL.Path != "/v1/workspaces/product/missions" || in.PreviewID != digest || r.Header.Get("Idempotency-Key") != "apply_once" {
				t.Error("wrong apply")
			}
		default:
			t.Error("extra request")
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"id": digest})
	}))
	defer server.Close()
	t.Setenv("ENSEMBLE_ORIGIN", server.URL)
	t.Setenv("ENSEMBLE_SPACE", "product")
	t.Setenv("ENSEMBLE_TOKEN", "local-test")
	t.Setenv("ENSEMBLE_REQUEST_ID", "apply_once")
	t.Setenv("ENSEMBLE_SNAPSHOT", "")
	for _, bad := range [][]string{
		{"preview", "first"}, {"preview", "--device", "--preview-id", digest, "first"},
		{"run", "--preview-id", digest, "first"}, {"run", "--device", "--preview-id", "short", "first"},
		{"run", "--device", "--preview-id", digest, "--preview-id", digest, "first"},
	} {
		if err := client(t.Context(), "", bad); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	if calls.Load() != 0 {
		t.Fatal("invalid preview reached server")
	}
	rest := []string{"--device", "--change", "--team-only", "Improve signup"}
	for _, args := range [][]string{append([]string{"preview"}, rest...), append([]string{"run", "--preview-id", digest}, rest...)} {
		if err := client(t.Context(), "", args); err != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != 2 {
		t.Fatal(calls.Load())
	}
}
