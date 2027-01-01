package config

import (
	"strings"
	"testing"
)

func TestPrivateFunctionPin(t *testing.T) {
	c, err := Read("../../examples/staging/workspace.json")
	if err != nil {
		t.Fatal(err)
	}
	w := &c.Workspaces[0]
	profile := *w.Sandbox
	profile.TestProgress = true
	pin := FunctionPin{File: "/run/ensemble/checks/contract.json", SHA256: strings.Repeat("c", 64), Review: strings.Repeat("a", 64)}
	profile.Function = &pin
	w.Sandbox = &profile
	if !profile.ValidFunction() || c.Validate() != nil {
		t.Fatal("valid contract rejected", c.Validate())
	}
	initial, installation := w.Binding(), c.Installation()[0].Digest
	for _, change := range []func(p *Sandbox){
		func(p *Sandbox) { p.Function.PairStatements = true },
		func(p *Sandbox) { p.Function.SHA256 = strings.Repeat("e", 64) }, func(p *Sandbox) { p.Function.Review = strings.Repeat("b", 64) }, func(p *Sandbox) { p.Function.File += "-next" }, func(p *Sandbox) { p.Function = nil },
	} {
		copy := profile
		f := pin
		copy.Function = &f
		change(&copy)
		w.Sandbox = &copy
		if w.Binding() == initial || c.Installation()[0].Digest == installation {
			t.Fatal("unpinned function config")
		}
	}
	for _, change := range []func(*Sandbox){
		func(p *Sandbox) { p.Function.File = p.Module }, func(p *Sandbox) { p.Function.File = "private.json" }, func(p *Sandbox) { p.Module = "checker.wasm" }, func(p *Sandbox) { p.Module = "/files/../checker.wasm" },
		func(p *Sandbox) { p.Function.File = "/checks/../secret.json" }, func(p *Sandbox) { p.Function.Review = "0" }, func(p *Sandbox) { p.Function.SHA256 = "0" }, func(p *Sandbox) { p.Snapshot = "" }, func(p *Sandbox) { p.TestProgress = false },
	} {
		copy := profile
		f := pin
		copy.Function = &f
		change(&copy)
		w.Sandbox = &copy
		if copy.ValidFunction() || c.Validate() == nil {
			t.Fatal("accepted inconsistent function config")
		}
	}
}

func TestHoldoutPin(t *testing.T) {
	c, err := Read("../../examples/staging/workspace.json")
	if err != nil {
		t.Fatal(err)
	}
	w := &c.Workspaces[0]
	s := w.Sandbox
	s.TestProgress = true
	s.Function = &FunctionPin{File: "/run/ensemble/checks/private.json", SHA256: strings.Repeat("c", 64), Review: strings.Repeat("a", 64)}
	h := HoldoutPin{File: "/run/ensemble/checks/extra.json", SHA256: strings.Repeat("e", 64)}
	s.Function.Holdout = &h
	if c.Validate() == nil {
		t.Fatal("unbound publication policy")
	}
	w.GitHub = &GitHub{TrustedCI: true, Key: "ACME_GITHUB", Snapshot: "other", Files: []string{"src/invite.js"}, Checks: map[string]int64{"tests": 1}, Base: "main", Repository: "acme/delivery", BotID: 1, App: 2, Installation: 3, RepoID: 4, Issue: 5, IssueID: 6}
	if c.Validate() == nil {
		t.Fatal("wrong GitHub snapshot")
	}
	w.GitHub.Snapshot = s.Snapshot
	if err = c.Validate(); err != nil {
		t.Fatal(err)
	}
	binding, installation := w.Binding(), c.Installation()[0].Digest
	fresh, relocated, strict := h, h, h
	strict.RequireEachFile = true
	fresh.SHA256 = strings.Repeat("7", 64)
	relocated.File += "-new"
	for _, copy := range []*HoldoutPin{nil, &fresh, &relocated, &strict} {
		s.Function.Holdout = copy
		if w.Binding() == binding || c.Installation()[0].Digest == installation {
			t.Fatal("extra tests did not invalidate prior consent")
		}
	}
	for _, bad := range []HoldoutPin{
		{File: "relative.json", SHA256: h.SHA256}, {File: "/wrong/../abc", SHA256: h.SHA256},
		{File: s.Function.File, SHA256: h.SHA256}, {File: s.Module, SHA256: h.SHA256},
		{File: h.File, SHA256: "bad"}, {File: h.File, SHA256: s.Function.SHA256}, {File: h.File, SHA256: s.Digest},
	} {
		s.Function.Holdout = &bad
		if s.ValidFunction() || c.Validate() == nil {
			t.Fatal("accepted inconsistent acceptance mount")
		}
	}
}
