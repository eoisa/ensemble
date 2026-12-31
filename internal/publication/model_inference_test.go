package publication

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/eoisa/isa-harness/internal/core"
)

// localPeer accepts only the system and user strings decoded from the two
// test envelopes. Never forward provider URLs, credentials or other headers.
// There is no network transport, inference branch or executable in the
// application for this fixture.
type localPeer struct {
	joint, portfolio     bool
	client               *http.Client
	input, output, steps int
}

func newLocalPeer(t *testing.T) *localPeer {
	t.Helper()
	address := os.Getenv("ISA_DEVICE_SOCKET")
	dir := filepath.Dir(address)
	if !filepath.IsAbs(address) || filepath.Clean(address) != address || filepath.Base(address) != "inference.sock" || !strings.HasPrefix(filepath.Base(dir), "isa-model.") {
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
	return &localPeer{client: &http.Client{Transport: tr, Timeout: 45 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (l *localPeer) infer(ctx context.Context, t *testing.T, system, prompt, role string) ([]byte, int, int) {
	t.Helper()
	l.steps++
	if system == "" || prompt == "" || l.steps > 40 {
		t.Fatal("unexpected model input or trial limit")
	}
	input := obj{
		"model": "isa-qwen3-4b", "temperature": 0, "seed": 23, "max_tokens": 1024, "stream": false,
		"response_format": obj{"type": "json_object"}, "chat_template_kwargs": obj{"enable_thinking": false},
		"messages": []obj{{"role": "system", "content": system}, {"role": "user", "content": prompt}},
	}
	if l.portfolio {
		input["temperature"], input["top_k"], input["top_p"] = 0.18, 20, 0.85
	}
	b, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(ctx, "POST", "http://localhost/v1/chat/completions", bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	r, err := l.client.Do(req)
	if err != nil {
		t.Fatal(err)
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
	if err != nil || r.StatusCode != 200 || out.Model != "isa-qwen3-4b" || len(out.Choices) != 1 || out.Choices[0].Reason != "stop" || out.Usage.Input <= 0 || out.Usage.Output <= 0 || out.Usage.Output > 1024 {
		if len(out.Choices) == 1 {
			t.Logf("incomplete role %s, finish %s", role, out.Choices[0].Reason)
		}
		t.Fatalf("incomplete reply (%d), model %q, usage %+v · %v", r.StatusCode, out.Model, out.Usage, err)
	}
	content := out.Choices[0].Message.Content
	t.Logf("Local %02d · %s · %d + %d tokens · %s", l.steps, role, out.Usage.Input, out.Usage.Output, content)
	l.input += out.Usage.Input
	l.output += out.Usage.Output
	return []byte(content), out.Usage.Input, out.Usage.Output
}

// Independently reconstruct the selection before comparing all effect
// receipts. The controller permits an omitted ID for a unique candidate.
func (l *localPeer) checkResult(t *testing.T, selected *string, d core.Detail) {
	t.Helper()
	if d.Mission.State != "delivered" {
		return
	}
	var patches []string
	passes := map[string]bool{}
	for _, a := range d.Artifacts {
		if a.Kind == "patch" {
			patches = append(patches, a.ID)
		}
		if a.Kind == "verdict" && a.Passed {
			passes[a.Verifies] = true
		}
	}
	if *selected == "" {
		if len(patches) != 1 {
			t.Fatal("no unique patch in the evidence")
		}
		*selected = patches[0]
		t.Log("The lead omitted an ID. The controller selected the only submitted patch.")
	}
	outcome := "Baseline 2/3 · Candidate 3/3"
	if d.Mission.DetachedPair {
		outcome = "Baseline 20/48 · Candidate 48/48"
	} else if l.joint {
		outcome = "Baseline 23/48 · Candidate 48/48"
	} else if d.Mission.SourceReview != "" {
		outcome = "Baseline 46/54 · Candidate 54/54"
	}
	if !passes[*selected] || !strings.Contains(d.Mission.Result, outcome) || !strings.Contains(d.Mission.Result, "Live product impact remains unmeasured") {
		t.Fatal("missing verified outcome")
	}
}
