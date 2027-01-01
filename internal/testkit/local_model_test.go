package testkit

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

// Use the same private Unix transport as the opt-in inference test. The
// third request returns a complete response from the wrong model.
func TestTwoLocalModelIdentities(t *testing.T) {
	serve := func(name string) string {
		t.Helper()
		dir, err := os.MkdirTemp("/tmp", "ensemble-model.*")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.RemoveAll(dir) })
		address := filepath.Join(dir, "inference.sock")
		listener, err := net.Listen("unix", address)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.Chmod(address, 0600); err != nil {
			listener.Close()
			t.Fatal(err)
		}
		server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var in struct {
				Model    string
				Messages []struct{ Content string }
			}
			if r.Method != "POST" || r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "" ||
				r.Header.Get("X-Api-Key") != "" || json.NewDecoder(r.Body).Decode(&in) != nil ||
				in.Model != name || len(in.Messages) != 2 {
				t.Error("unexpected local request")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			reply := name
			if in.Messages[1].Content == "wrong identity" {
				reply = "ensemble-qwen3-4b"
			}
			fmt.Fprintf(w, `{"model":%q,"choices":[{"message":{"content":"{}"},"finish_reason":"stop"}],"usage":{"prompt_tokens":12,"completion_tokens":2}}`, reply)
		})}
		done := make(chan error, 1)
		go func() { done <- server.Serve(listener) }()
		t.Cleanup(func() {
			server.Close()
			if err := <-done; err != http.ErrServerClosed {
				t.Error(err)
			}
		})
		return address
	}
	t.Setenv("ENSEMBLE_DEVICE_SOCKET", serve("ensemble-qwen3-4b"))
	t.Setenv("ENSEMBLE_SECOND_SOCKET", serve("ensemble-qwen3-8b"))
	first, second := NewLocalModel(t), NewSecondLocalModel(t)
	for _, m := range []*LocalModel{first, second} {
		s, i, o, err := m.Infer(t.Context(), "system", "example", 4, false)
		if err != nil || s != "{}" || i != 12 || o != 2 {
			t.Fatal("missing verified model response", err)
		}
	}
	if _, _, _, err := second.Infer(t.Context(), "system", "wrong identity", 4, false); err == nil {
		t.Fatal("accepted a response from the other model")
	}
}
