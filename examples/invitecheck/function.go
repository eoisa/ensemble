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
// are no JS host bindings. Each VM receives only the input values for
// its own example. Never serialize user output or exceptions into evidence.
func functionChecks() bool {
	var request struct {
		project.FunctionChecks
		Object *project.FunctionChecks `json:"objectSuite"`
	}
	// Keep the original suite bound, plus the small object envelope.
	if json.NewDecoder(io.LimitReader(os.Stdin, (64<<10)+32)).Decode(&request) != nil {
		return false
	}
	checks := request.FunctionChecks
	if checks.ObjectFields != nil {
		return false
	}
	if request.Object != nil {
		if checks.Cases != nil || request.Object.ObjectFields == nil {
			return false
		}
		checks = *request.Object
	}
	if checks.CheckObjectFields() != nil || len(checks.Cases) < 2 || len(checks.Cases) > 96 || !project.Modifiable(checks.Path) {
		return false
	}
	if len(checks.Helpers) > 3 {
		return false
	}
	paths := make([]string, 0, 1+len(checks.Helpers))
	for _, helper := range checks.Helpers {
		paths = append(paths, helper.Path)
	}
	var programs []checkedProgram
	for i, path := range append(paths, checks.Path) {
		name := checks.Function
		if i < len(checks.Helpers) {
			name = checks.Helpers[i].Function
		}
		if !project.Modifiable(path) {
			return false
		}
		source, err := os.ReadFile("/" + path)
		if err != nil || len(source) > 4096 {
			return false
		}
		program, ok := checkedEntry(path, string(source), name, len(checks.Helpers) == 0)
		if !ok {
			return false
		}
		programs = append(programs, program)
	}
	return runCases(programs, checks)
}

func runCases(programs []checkedProgram, checks project.FunctionChecks) bool {

	passed := 0
	for i, test := range checks.Cases {
		vm := goja.New()
		vm.SetMaxCallStackSize(100)
		args := make([]goja.Value, len(test.Args))
		if checks.ObjectFields != nil {
			// Define ordinary own properties on a fresh native JS object.
			// A Go map would expose a host-backed object to product code.
			event := vm.NewObject()
			for k, field := range checks.ObjectFields {
				if err := event.DefineDataProperty(field, vm.ToValue(test.Args[k].Value), goja.FLAG_TRUE, goja.FLAG_TRUE, goja.FLAG_TRUE); err != nil {
					return false
				}
			}
			args = []goja.Value{event}
		} else {
			for k, arg := range test.Args {
				args[k] = vm.ToValue(arg.Value)
			}
		}
		var f goja.Callable
		for _, program := range programs {
			var ok bool
			f, ok = program.load(vm)
			if !ok {
				return false
			}
		}
		got, err := f(goja.Undefined(), args...)
		if err == nil && got != nil && vm.ToValue(test.Expect.Value).StrictEquals(got) {
			passed++
		}
		completed(uint32(i + 1))
	}
	message := fmt.Sprintf("%s passed %d of %d protected examples", checks.Function, passed, len(checks.Cases))
	grade := map[string]any{"checks": len(checks.Cases), "passed": passed, "summary": message}
	if checks.ObjectFields != nil {
		grade["objectInput"] = true
	}
	return json.NewEncoder(os.Stdout).Encode(grade) == nil
}
