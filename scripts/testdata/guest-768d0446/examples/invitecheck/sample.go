//go:build wasip1 && wasm

package main

import (
	"encoding/json"
	"io"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/dop251/goja"
	"github.com/eoisa/isa-harness/internal/project"
)

// These are generic examples, independent of protected tests. They can coincide
// with protected inputs by chance. No expected values are sent to this mode.
func sample() bool {
	var req struct{ Path, Function string }
	if json.NewDecoder(io.LimitReader(os.Stdin, 1024)).Decode(&req) != nil || !project.Modifiable(req.Path) || len(req.Function) > 64 {
		return false
	}
	src, err := os.ReadFile("/" + req.Path)
	if err != nil || len(src) > 3200 {
		return false
	}
	declaration := regexp.MustCompile(`(?m)^[ \t]*function[ \t]+` + regexp.QuoteMeta(req.Function) + `[ \t]*\(([ \ta-zA-Z0-9_$,]+)\)`)
	fields := declaration.FindStringSubmatch(string(src))
	if len(fields) != 2 {
		return false
	}
	arity := len(strings.Split(fields[1], ","))
	if arity < 1 || arity > 8 {
		return false
	}
	program, err := goja.Compile("function.js", string(src), true)
	if err != nil {
		return false
	}
	probes := [][8]any{
		{1, 2, 1, 1, 1, 1, 1, 1}, {3, 4, 0, 2, 1, 1, 1, 1}, {7, 10, 2, 3, 1, 1, 1, 1},
		{4, 4, 1, 0, 1, 1, 1, 1}, {8, 3, 2, 0, 1, 1, 1, 1}, {8, 3, 0, 0, 1, 1, 1, 1},
		{0, 0, 0, 0, 0, 0, 0, 0}, {-1, 2, 3, 4, 5, 6, 7, 8},
		{"Example", true, "A", false, 1, 2, 3, 4}, {"Example", false, "B", true, 1, 2, 3, 4},
		{"", false, "", false, 0, 0, 0, 0},
	}
	seen := map[string]bool{}
	var pairs []string
	size := 0
	for _, row := range probes {
		data, _ := json.Marshal(row[:arity])
		if seen[string(data)] {
			continue
		}
		seen[string(data)] = true
		vm := goja.New()
		vm.SetMaxCallStackSize(100)
		if _, err := vm.RunProgram(program); err != nil {
			return false
		}
		f, ok := goja.AssertFunction(vm.Get(req.Function))
		if !ok {
			return false
		}
		args := make([]goja.Value, arity)
		for i := range args {
			args[i] = vm.ToValue(row[i])
		}
		v, err := f(goja.Undefined(), args...)
		if err != nil || v == nil {
			continue
		}
		// Never call a user-defined conversion or disclose an exception.
		var formatted string
		switch {
		case goja.IsNumber(v):
			n := v.ToFloat()
			if math.IsNaN(n) || math.IsInf(n, 0) {
				continue
			}
			formatted = strconv.FormatFloat(n, 'g', -1, 64)
		case goja.IsString(v):
			s := v.String()
			if !project.SafeText(s, 48) {
				continue
			}
			b, _ := json.Marshal(s)
			formatted = string(b)
		case vm.ToValue(true).StrictEquals(v):
			formatted = "true"
		case vm.ToValue(false).StrictEquals(v):
			formatted = "false"
		default:
			continue
		}
		pair := "(" + string(data[1:len(data)-1]) + ") → " + formatted
		if size+len(pair) > 460 {
			break
		}
		pairs = append(pairs, pair)
		size += len(pair) + 4
	}
	return len(pairs) > 0 && json.NewEncoder(os.Stdout).Encode(map[string]string{"samples": strings.Join(pairs, " · ")}) == nil
}
