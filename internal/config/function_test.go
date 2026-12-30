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
	pin := FunctionPin{File: "/run/isa/checks/contract.json", SHA256: strings.Repeat("c", 64), Review: strings.Repeat("a", 64)}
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
