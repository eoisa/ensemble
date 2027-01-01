//go:build wasip1 && wasm

// This checker is compiled for the WASI guest only. Proposed JavaScript
// runs in a fresh ECMAScript VM inside that guest.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/dop251/goja"
)

//go:wasmimport ensemble_checker completed
func completed(ordinal uint32)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "sample" {
		if !sample() {
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "function" {
		if !functionChecks() {
			os.Exit(1)
		}
		return
	}
	b, err := os.ReadFile("/src/invite.js")
	if err != nil || len(b) > 16<<10 {
		os.Exit(1)
	}
	program, err := goja.Compile("invite.js", string(b), true)
	if err != nil {
		os.Exit(1)
	}
	type group struct {
		name          string
		total, passed int
	}
	groups := []group{{name: "direct invitations"}, {name: "after sign-in"}, {name: "denials"}, {name: "unaffected"}}
	total, passed := 0, 0
	// Exercise both sides of each policy boundary with multiple independent
	// account and workspace values. Keep the oracle outside the JS context.
	for i := range 6 {
		for _, returning := range []bool{false, true} {
			for _, kind := range []string{"valid", "expired", "revoked", "reused", "other-email", "other-workspace", "absent"} {
				address := fmt.Sprintf("member%d@product.example", i*13+2)
				home := fmt.Sprintf("home-%d", 37+i)
				target := fmt.Sprintf("team-%d", 11*i+5)
				memberships := []string{home, target}
				if i%2 == 0 {
					memberships = []string{"public", target, home, "shared"}
				}
				user := map[string]any{"email": address, "defaultWorkspace": home, "memberships": memberships}
				invitation := map[string]any{"email": address, "workspace": target, "state": "valid"}
				want, n := "denied", 2
				switch kind {
				case "valid":
					want = target
					if returning {
						n = 1
					} else {
						n = 0
					}
				case "expired", "revoked", "reused":
					invitation["state"] = kind
				case "other-email":
					invitation["email"] = "different@product.example"
				case "other-workspace":
					invitation["workspace"] = "not-a-member"
				case "absent":
					want = home
					n = 3
				}
				vm := goja.New()
				vm.SetMaxCallStackSize(100)
				if _, err = vm.RunProgram(program); err != nil {
					os.Exit(1)
				}
				enter, ok := goja.AssertFunction(vm.Get("enterWorkspace"))
				if !ok {
					os.Exit(1)
				}
				invite := vm.ToValue(invitation)
				if kind == "absent" {
					invite = goja.Null()
				}
				got, err := enter(goja.Undefined(), vm.ToValue(user), invite, vm.ToValue(returning))
				total++
				groups[n].total++
				if err == nil && goja.IsString(got) && got.String() == want {
					passed++
					groups[n].passed++
				}
				// Only the protected host language reports completed checks.
				completed(uint32(total))
			}
		}
	}
	var summary []string
	for _, g := range groups {
		summary = append(summary, fmt.Sprintf("%s %d/%d", g.name, g.passed, g.total))
	}
	if err := json.NewEncoder(os.Stdout).Encode(map[string]any{"checks": total, "passed": passed, "summary": strings.Join(summary, " · ")}); err != nil {
		os.Exit(1)
	}
}
