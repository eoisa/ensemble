package config

import (
	"strings"
	"testing"
)

func TestSinglePilotConfiguration(t *testing.T) {
	c := hosted()
	w := &c.Workspaces[0]
	w.Sandbox = &Sandbox{Module: "/operator/test.wasm", Digest: strings.Repeat("a", 64), TestProgress: true, Snapshot: "phase",
		Function: &FunctionPin{File: "/operator/tests.json", SHA256: strings.Repeat("d", 64), Review: strings.Repeat("e", 64)}}
	w.GitHub = &GitHub{Key: "PUBLISHER_SECRET", Snapshot: "phase", Files: []string{"welcome.js"}, TrustedCI: true}
	r := validModel()
	w.Routes = map[string]Route{"lead": r, "reviewer": r, "builder": r}
	original := c.Installation()[0].Digest
	w.Policy.SinglePilot = true
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	if c.Installation()[0].Digest == original {
		t.Fatal("policy change did not invalidate deployment")
	}
	for name, change := range map[string]func(*Workspace){
		"no verifier":               func(w *Workspace) { w.Sandbox = nil },
		"no publication":            func(w *Workspace) { w.GitHub = nil },
		"no function":               func(w *Workspace) { w.Sandbox.Function = nil },
		"other repository snapshot": func(w *Workspace) { w.GitHub.Snapshot = "other" },
		"no lead":                   func(w *Workspace) { w.Routes = map[string]Route{"builder": r} },
		"no builder":                func(w *Workspace) { w.Routes = map[string]Route{"lead": r} },
		"unisolated CI":             func(w *Workspace) { w.GitHub.TrustedCI = false },
		"no paths":                  func(w *Workspace) { w.GitHub.Files = nil },
	} {
		changed := *w
		g, s := *w.GitHub, *w.Sandbox
		changed.GitHub, changed.Sandbox = &g, &s
		change(&changed)
		cfg := c
		cfg.Workspaces = []Workspace{changed}
		if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "singlePilot") {
			t.Fatal(name, err)
		}
	}
}
