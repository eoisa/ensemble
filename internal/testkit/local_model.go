// Synthetic provider transports share local inference only. No
// credentials, files, headers or URLs cross from the remote envelopes.
package testkit

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// LocalModel accepts plain text in a test process, never an HTTP request.
type LocalModel struct {
	client *http.Client
	name   string
}

// NewLocalModel only connects to the private Unix socket prepared by scripts/with-device.
func NewLocalModel(t *testing.T) *LocalModel {
	t.Helper()
	return privateModel(t, os.Getenv("ENSEMBLE_DEVICE_SOCKET"), "ensemble-qwen3-4b")
}

// NewSecondLocalModel uses a second private socket and a distinct model identity.
// This test helper never accepts a remote endpoint or provider credentials.
func NewSecondLocalModel(t *testing.T) *LocalModel {
	t.Helper()
	address := os.Getenv("ENSEMBLE_SECOND_SOCKET")
	first, err := os.Lstat(os.Getenv("ENSEMBLE_DEVICE_SOCKET"))
	second, other := os.Lstat(address)
	if err != nil || other != nil || os.SameFile(first, second) {
		t.Fatal("expected two distinct inference sockets")
	}
	return privateModel(t, address, "ensemble-qwen3-8b")
}

func privateModel(t *testing.T, address, name string) *LocalModel {
	t.Helper()
	dir := filepath.Dir(address)
	if !filepath.IsAbs(address) || filepath.Clean(address) != address || filepath.Base(address) != "inference.sock" || !strings.HasPrefix(filepath.Base(dir), "ensemble-model.") {
		t.Fatal("run with scripts/with-device")
	}
	for _, part := range []string{dir, address} {
		fi, err := os.Lstat(part)
		if err != nil {
			t.Fatal(err)
		}
		stat, ok := fi.Sys().(*syscall.Stat_t)
		if !ok || int(stat.Uid) != os.Getuid() || fi.Mode().Perm()&0077 != 0 || part == dir && !fi.IsDir() || part == address && fi.Mode()&os.ModeSocket == 0 {
			t.Fatal("expected a private socket")
		}
	}
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", address)
	}}
	t.Cleanup(tr.CloseIdleConnections)
	return &LocalModel{name: name, client: &http.Client{Transport: tr, Timeout: 45 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// Infer uses measured token counts. Refuse incomplete or truncated responses.
func (l *LocalModel) Infer(ctx context.Context, system, prompt string, limit int, explore bool) (string, int, int, error) {
	if system == "" || prompt == "" || limit > 1024 || limit < 1 {
		return "", 0, 0, fmt.Errorf("invalid local model input")
	}
	input := map[string]any{
		"model": l.name, "temperature": 0, "seed": 23, "max_tokens": limit, "stream": false,
		"response_format": map[string]any{"type": "json_object"}, "chat_template_kwargs": map[string]any{"enable_thinking": false},
		"messages": []map[string]any{{"role": "system", "content": system}, {"role": "user", "content": prompt}},
	}
	if explore {
		input["temperature"], input["top_k"], input["top_p"] = 0.18, 20, 0.85
	}
	b, err := json.Marshal(input)
	if err != nil {
		return "", 0, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", "http://localhost/v1/chat/completions", bytes.NewReader(b))
	if err != nil {
		return "", 0, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	r, err := l.client.Do(req)
	if err != nil {
		return "", 0, 0, err
	}
	defer r.Body.Close()
	var out struct {
		Model   string
		Choices []struct {
			Message struct{ Content string }
			Reason  string `json:"finish_reason"`
		}
		Usage struct {
			Input  int `json:"prompt_tokens"`
			Output int `json:"completion_tokens"`
		}
	}
	err = json.NewDecoder(io.LimitReader(r.Body, 1<<18)).Decode(&out)
	if err != nil || r.StatusCode != 200 || out.Model != l.name || len(out.Choices) != 1 || out.Choices[0].Reason != "stop" || out.Usage.Input <= 0 || out.Usage.Output <= 0 || out.Usage.Output > limit {

		return "", 0, 0, fmt.Errorf("incomplete reply (%d), model %q, usage %+v · %v", r.StatusCode, out.Model, out.Usage, err)
	}
	return out.Choices[0].Message.Content, out.Usage.Input, out.Usage.Output, nil
}
