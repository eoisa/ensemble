package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/core"
)

func TestPreparedVerifierScopes(t *testing.T) {
	t.Setenv("ENSEMBLE_EVALUATOR", "")
	t.Setenv("ENSEMBLE_DEVICE_CHECKER", "")
	b := []byte("\x00asm\x01\x00\x00\x00")
	alt := append(append([]byte(nil), b...), 5, 3, 1, 0, 1) // one page of linear memory
	pin := func(name string, raw []byte) *config.Sandbox {
		path := filepath.Join(t.TempDir(), name+".wasm")
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		return &config.Sandbox{Module: path, Digest: core.Digest(raw), Snapshot: "src_app"}
	}
	first := pin("one", b)
	other := pin("two", alt)
	a := core.Scope{Tenant: "one", Space: "product"}
	b2 := core.Scope{Tenant: "two", Space: "product"}
	c := core.Scope{Tenant: "three", Space: "product"}
	d := core.Scope{Tenant: "four", Space: "product"}
	profile := &config.Evaluator{Module: first.Module, Digest: first.Digest}
	cfg := &config.Config{Workspaces: []config.Workspace{
		{Scope: a, Sandbox: first, Evaluator: profile},
		{Scope: b2, Sandbox: pin("also", b)},
		{Scope: c, Sandbox: other, Evaluator: profile},
		{Scope: d, Evaluator: profile},
	}}
	var checks evaluators
	defer checks.Close()
	ctx := t.Context()
	if err := checks.Open(ctx, cfg, 4, 0); err != nil {
		t.Fatal(err)
	}
	if checks.verifiers != nil {
		t.Fatal("prepared verifiers before provider validation")
	}
	if err := checks.prepareVerifiers(ctx, cfg, 0); err != nil {
		t.Fatal(err)
	}
	if len(checks.profiles) != 3 || len(checks.modules) != 3 || len(checks.verifiers) != 3 || len(checks.opened) != 2 {
		t.Fatal("wrong number of grants or compiled modules")
	}
	if checks.modules[b2] != nil || checks.profiles[b2] != "" || checks.verifiers[d] != nil {
		t.Fatal("a verifier created an evaluation grant or vice versa")
	}
	if checks.verifiers[a] == nil || checks.verifiers[a] != checks.modules[a] || checks.verifiers[b2] != checks.modules[a] {
		t.Fatal("expected reuse of the same authenticated module")
	}
	if checks.verifiers[c] == nil || checks.modules[c] == checks.verifiers[c] || checks.verifiers[c].Digest() != other.Digest {
		t.Fatal("unexpected reuse for a different source verifier")
	}
}

func TestPreparedVerifierDedicatedAndInvalid(t *testing.T) {
	t.Setenv("ENSEMBLE_EVALUATOR", "")
	t.Setenv("ENSEMBLE_DEVICE_CHECKER", "")
	path := filepath.Join(t.TempDir(), "one.wasm")
	raw := []byte("\x00asm\x01\x00\x00\x00")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	q := core.Scope{Tenant: "one", Space: "product"}
	checker := &config.Sandbox{Module: path, Digest: core.Digest(raw)}
	cfg := &config.Config{Workspaces: []config.Workspace{{Scope: q, Sandbox: checker, Evaluator: &config.Evaluator{Module: path, Digest: checker.Digest}}}}
	var checks evaluators
	defer checks.Close()
	if err := checks.Open(t.Context(), cfg, 4, 0); err != nil {
		t.Fatal(err)
	}
	// Simulate the cache entry of a matrix child with the same digest.
	// The child must never be selected to run a task verifier.
	if err := checks.prepareVerifiers(t.Context(), cfg, 2); err != nil {
		t.Fatal(err)
	}
	if len(checks.opened) != 2 || checks.modules[q] == nil || checks.verifiers[q] == nil || checks.verifiers[q] == checks.modules[q] {
		t.Fatal("borrowed a matrix runtime")
	}
	checker.Digest = core.Digest([]byte("changed"))
	if err := checks.prepareVerifiers(t.Context(), cfg, 2); err == nil || checks.verifiers[q] != nil {
		t.Fatal("accepted a changed checker digest")
	}
	if err := os.WriteFile(path, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := checks.prepareVerifiers(t.Context(), cfg, 2); err == nil || checks.verifiers[q] != nil {
		t.Fatal("accepted an invalid checker before taking work")
	}
}
