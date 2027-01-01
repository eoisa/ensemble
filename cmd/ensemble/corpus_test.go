package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/eoisa/ensemble/internal/core"
)

func TestCorpusCommand(t *testing.T) {
	t.Setenv("ENSEMBLE_SNAPSHOT", "other")
	for _, in := range [][]string{{"--corpus", ""}, {"--corpus", "src", "--change", "Title"}, {"--device", "--corpus", "src", "Title"}, {"--forum", "--corpus", "src", "Title"}, {"--corpus", "src", "--report", "Title"}} {
		if _, err := missionRequest(in); err == nil {
			t.Fatal(in)
		}
	}
	got, err := missionRequest([]string{"--corpus", "src", "--measure", "100", "--after", "1", "--seconds", "4"})
	if err != nil || got.Mode != core.Evaluation || got.Goal == "" || got.Snapshot != "src" || got.Measurement == nil || got.Measurement.Target != 100 || got.LocalModel != "" || got.Forum || got.Publish {
		t.Fatal(got, err)
	}
	var raw, manifest bytes.Buffer
	ctx := t.Context()
	file := filepath.Join(t.TempDir(), "inputs.ndjson")
	if err := corpusCommand(ctx, []string{"example", "--waitlist", "--jobs", "5", "--cases", "4"}, &raw); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, raw.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if err := corpusCommand(ctx, []string{"check", file}, &manifest); err != nil || !strings.Contains(manifest.String(), `"jobs":5`) {
		t.Fatal(err)
	}
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seq := requests.Add(1)
		data, _ := io.ReadAll(r.Body)
		if !bytes.Equal(data, raw.Bytes()) || r.Header.Get("Content-Type") != "application/x-ndjson" || r.Header.Get("Idempotency-Key") == "" {
			t.Error("wrong wire payload")
		}
		m := manifest.String()
		if seq == 2 {
			m = strings.Replace(m, `"cases":20`, `"cases":21`, 1)
		}
		_, _ = io.WriteString(w, `{"id":"test","manifest":`+m+`}`)
	}))
	defer server.Close()
	c := apiClient{origin: server.URL}
	if err := c.importCorpus(ctx, "/", file, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := c.importCorpus(ctx, "/", file, io.Discard); err == nil {
		t.Fatal("mismatched receipt")
	}
	if err := os.WriteFile(file, raw.Bytes()[:raw.Len()/2], 0600); err != nil {
		t.Fatal(err)
	}
	if err := c.importCorpus(ctx, "/", file, io.Discard); err == nil || requests.Load() != 2 {
		t.Fatal("truncated file sent")
	}
}

func TestMatrixCommand(t *testing.T) {
	t.Setenv("ENSEMBLE_SNAPSHOT", "other")
	const path = "../../web/public/invitation-matrix.ndjson"
	var b bytes.Buffer
	if err := corpusCommand(t.Context(), []string{"check", path}, &b); err != nil {
		t.Fatal(err)
	}
	var result struct {
		Digest     string `json:"digest"`
		Matrix     string `json:"matrix"`
		JobSeconds int    `json:"jobSeconds"`
		Jobs       int    `json:"jobs"`
		Retries    int    `json:"retries"`
	}
	if err := json.Unmarshal(b.Bytes(), &result); err != nil || len(result.Digest) != 64 || len(result.Matrix) != 64 || result.Digest == result.Matrix || result.JobSeconds*(result.Jobs+result.Retries) != 150 {
		t.Fatal(err, result)
	}
	m, err := missionRequest([]string{"--corpus", "src", "--matrix-id", result.Digest, "Evaluate the invitations"})
	if err != nil || m.MatrixID != result.Digest || m.Mode != core.Evaluation || m.Snapshot != "src" {
		t.Fatal(err, m)
	}
	for _, args := range [][]string{{"--matrix-id", result.Digest, "Goal"}, {"--corpus", "src", "--matrix-id", "wrong", "Goal"}, {"--corpus", "src", "--matrix-id", result.Digest, "--device", "Goal"}} {
		if _, err := missionRequest(args); err == nil {
			t.Fatal(args)
		}
	}
	for _, args := range [][]string{{path, "absent"}, {"--matrix-id", result.Matrix, path, "absent"}, {"--matrix-id", strings.Repeat("a", 64), path, "absent"}} {
		if err := replay(t.Context(), args, io.Discard); err == nil || !strings.Contains(err.Error(), "requires --matrix-id") {
			t.Fatal("missing confirmation", err)
		}
	}
}

func TestScaleReviewFlags(t *testing.T) {
	for _, args := range [][]string{{"--review-large", "x"}, {"--review-slots", "16", "x"}, {"--review-slots", "1001", "x"}, {"--review-slots", "35001", "--review-large", "x"}, {"--device", "--review-slots", "32", "x"}} {
		if _, err := missionRequest(args); err == nil {
			t.Error("accepted", args)
		}
	}
	m, err := missionRequest([]string{"--corpus", "src", "--review-slots", "25000", "--review-large", "--measure", "25000", "Evaluate"})
	if err != nil || !m.ReviewLarge || m.ReviewSlots != 25000 || m.Measurement == nil || m.Measurement.Target != 25000 || m.Publish {
		t.Fatal(m, err)
	}
}
