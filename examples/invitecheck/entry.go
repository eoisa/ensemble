//go:build wasip1 && wasm

package main

import (
	"github.com/dop251/goja"
	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/parser"
	"github.com/eoisa/isa-harness/internal/project"
)

type checkedProgram struct {
	code   *goja.Program
	name   string
	module bool
}

// Parse only in the isolated guest. The module form has exactly one
// exported declaration. Bind it inside a strict lexical block and return
// its value, keeping the binding off the global object. No module loader
// or source map reader is installed.
func checkedEntry(path, source, name string, standalone bool) (checkedProgram, bool) {
	text, module := project.ModuleEntry(source, name)
	if !module {
		p, err := goja.Compile(path, source, true)
		return checkedProgram{p, name, false}, err == nil
	}
	if !standalone {
		return checkedProgram{}, false
	}
	tree, err := goja.Parse(path, text, parser.WithDisableSourceMaps)
	if err != nil || len(tree.Body) != 1 {
		return checkedProgram{}, false
	}
	declaration, ok := tree.Body[0].(*ast.FunctionDeclaration)
	if !ok || declaration.Function == nil {
		return checkedProgram{}, false
	}
	fn := declaration.Function
	if fn.Name == nil || fn.Name.Name.String() != name || fn.Generator || fn.Async {
		return checkedProgram{}, false
	}
	tree.Body = []ast.Statement{&ast.BlockStatement{
		LeftBrace: fn.Idx0(), RightBrace: fn.Idx1() - 1,
		List: []ast.Statement{declaration, &ast.ExpressionStatement{Expression: fn.Name}},
	}}
	code, err := goja.CompileAST(tree, true)
	return checkedProgram{code, name, true}, err == nil
}

func (p checkedProgram) load(vm *goja.Runtime) (goja.Callable, bool) {
	value, err := vm.RunProgram(p.code)
	if err != nil {
		return nil, false
	}
	if !p.module {
		value = vm.Get(p.name)
	}
	return goja.AssertFunction(value)
}
