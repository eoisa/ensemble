package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/eoisa/isa-harness/internal/config"
)

func TestLocalProbe(t *testing.T) {
	for _, test := range []string{"ok", "stale", "redirect", "unbuilt", "missing"} {
		t.Run(test, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Host != "harness.example.org" || r.Header.Get("Authorization") != "" {
					t.Error("wrong host or credentials")
				}
				switch r.URL.Path {
				case "/readyz":
					if test == "stale" {
						http.Error(w, "unavailable", 503)
						return
					}
					if test == "redirect" {
						http.Redirect(w, r, "/other", 307)
						return
					}
					_, _ = w.Write([]byte(`{"ok":true}`))
				case "/":
					if test != "unbuilt" {
						_, _ = w.Write([]byte(`<script src="/assets/app-abc.js"></script>`))
					}
				case "/assets/app-abc.js":
					if test != "missing" {
						_, _ = w.Write([]byte(strings.Repeat("x", 1100)))
					}
				default:
					t.Error("followed redirect")
				}
			}))
			defer srv.Close()
			cfg := config.Config{Origin: "https://harness.example.org"}
			if (probe(t.Context(), &cfg, srv.Listener.Addr().String()) == nil) != (test == "ok") {
				t.Fatal("unexpected result")
			}
		})
	}
	if probe(t.Context(), &config.Config{Origin: "https://harness.example.org"}, "external.example.org:7310") == nil {
		t.Fatal("external connection allowed")
	}
}
