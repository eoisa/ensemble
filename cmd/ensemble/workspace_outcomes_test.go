package main

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestWorkspaceOutcomesCommand(t *testing.T) {
	var count atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test" || r.Method != "GET" || r.URL.Path != "/v1/workspace-outcomes" {
			t.Errorf("wrong report request %s %s", r.Method, r.URL.Path)
		}
		q := r.URL.Query()
		switch count.Add(1) {
		case 1:
			if len(q) != 1 || q.Get("window") != "7d" {
				t.Errorf("wrong default %v", q)
			}
		case 2:
			if len(q) != 2 || q.Get("window") != "24h" || q.Get("until") != "2027-01-01T10:00:00Z" {
				t.Errorf("wrong window %v", q)
			}
		default:
			t.Error("unexpected request")
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"complete":true,"groups":[]}`))
	}))
	defer server.Close()
	t.Setenv("ENSEMBLE_ORIGIN", server.URL)
	t.Setenv("ENSEMBLE_SPACE", "product")
	t.Setenv("ENSEMBLE_TOKEN", "test")
	for _, args := range [][]string{{"workspace-outcomes"}, {"workspace-outcomes", "--window", "24h", "--until", "2027-01-01T10:00:00Z"}} {
		if err := client(t.Context(), "", args); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"workspace-outcomes", "member"}, {"workspace-outcomes", "--window="}, {"workspace-outcomes", "--until="}, {"workspace-outcomes", "--window", "24h", "--window", "7d"}, {"outcomes", "--window", "7d"}} {
		if err := client(t.Context(), "", args); err == nil {
			t.Fatal(args)
		}
	}
	if count.Load() != 2 {
		t.Fatal(count.Load())
	}
}
