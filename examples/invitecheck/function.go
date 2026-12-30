//go:build wasip1 && wasm

package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/dop251/goja"
	"github.com/eoisa/isa-harness/internal/project"
)

// The host passes a validated, immutable suite through WASI stdin. There
// are no JS host bindings. Each VM receives only the scalar arguments for
// its own example. Never serialize user output or exceptions into evidence.
func functionChecks() bool {
	var checks project.FunctionChecks
	if json.NewDecoder(io.LimitReader(os.Stdin, 64<<10)).Decode(&checks) != nil || len(checks.Cases) < 2 || len(checks.Cases) > 96 || !project.Modifiable(checks.Path) {
		return false
	}
	source, err := os.ReadFile("/" + checks.Path)
	if err != nil || len(source) > 4096 {
		return false
	}
	program, err := goja.Compile("function.js", string(source), true)
	if err != nil {
		return false
	}
	passed := 0
	for i, test := range checks.Cases {
		vm := goja.New()
		vm.SetMaxCallStackSize(100)
		if _, err := vm.RunProgram(program); err != nil {
			return false
		}
		f, ok := goja.AssertFunction(vm.Get(checks.Function))
		if !ok {
			return false
		}
		args := make([]goja.Value, len(test.Args))
		for k, arg := range test.Args {
			args[k] = vm.ToValue(arg.Value)
		}
		got, err := f(goja.Undefined(), args...)
		if err == nil && got != nil && vm.ToValue(test.Expect.Value).StrictEquals(got) {
			passed++
		}
		completed(uint32(i + 1))
	}
	message := fmt.Sprintf("%s passed %d of %d protected examples", checks.Function, passed, len(checks.Cases))
	return json.NewEncoder(os.Stdout).Encode(map[string]any{"checks": len(checks.Cases), "passed": passed, "summary": message}) == nil
}
