// Package policy checks a restricted, typed Boolean expression. There are
// no user extensions, dynamic calls, macros, I/O or host functions.
package policy

import (
	"errors"
	"regexp"
	"slices"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/common/ast"
	"cel.dev/cel-go/common/operators"
	"cel.dev/cel-go/common/types"

	"github.com/eoisa/isa-harness/internal/project"
)

var (
	errPolicy     = errors.New("use a Boolean CEL decision with only declared Boolean and integer inputs, comparisons, logic and conditionals")
	ErrEvaluation = errors.New("policy returned no Boolean decision")
	namePattern   = regexp.MustCompile("^[A-Za-z][A-Za-z0-9_]{0,47}$")
	textPattern   = regexp.MustCompile("^[a-zA-Z0-9_!&|<>=()?: \t\r\n-]+$")
)

type Policy struct {
	program cel.Program
	names   []string
	boolean []bool
}

func Compile(text string, names []string, samples []project.Scalar) (*Policy, error) {
	if len(names) == 0 || len(names) > 8 || len(names) != len(samples) || len(text) > 3200 || !textPattern.MatchString(text) {
		return nil, errPolicy
	}
	allowed := map[string]bool{}
	options := []cel.EnvOption{cel.ClearMacros(), cel.ParserExpressionSizeLimit(3200),
		cel.ParserRecursionLimit(40), cel.ExpressionNodeLimit(128), cel.ExpressionNestingDepthLimit(32)}
	p := &Policy{names: append([]string(nil), names...), boolean: make([]bool, len(names))}
	for i, n := range names {
		if !namePattern.MatchString(n) || allowed[n] {
			return nil, errPolicy
		}
		allowed[n] = true
		switch samples[i].Value.(type) {
		case int64:
			options = append(options, cel.Variable(n, cel.IntType))
		case bool:
			p.boolean[i] = true
			options = append(options, cel.Variable(n, cel.BoolType))
		default:
			return nil, errPolicy
		}
	}
	env, err := cel.NewEnv(options...)
	if err != nil {
		return nil, errPolicy
	}
	tree, issues := env.Compile(text)
	if issues.Err() != nil || tree == nil || tree.OutputType() != cel.BoolType || !accept(tree.NativeRep().Expr(), allowed) {
		return nil, errPolicy
	}
	p.program, err = env.Program(tree, cel.CostLimit(256))
	if err != nil {
		return nil, errPolicy
	}
	return p, nil
}

func accept(e ast.Expr, allowed map[string]bool) bool {
	switch e.Kind() {
	case ast.IdentKind:
		return allowed[e.AsIdent()]
	case ast.LiteralKind:
		switch v := e.AsLiteral().(type) {
		case types.Bool:
			return true
		case types.Int:
			return v >= -1_000_000_000 && v <= 1_000_000_000
		}
	case ast.CallKind:
		call := e.AsCall()
		if call.IsMemberFunction() {
			return false
		}
		switch call.FunctionName() {
		case operators.Equals, operators.NotEquals, operators.Greater, operators.GreaterEquals, operators.Less, operators.LessEquals, operators.LogicalAnd, operators.LogicalOr, operators.LogicalNot, operators.Conditional:
			for _, arg := range call.Args() {
				if !accept(arg, allowed) {
					return false
				}
			}
			return true
		}
	}
	return false
}

// A job owns its input environment. Only the compiled program is shared.
type Job struct {
	policy *Policy
	vars   bindings
}

// CEL resolves only the names it needs. Keep the arguments borrowed from
// the current comparison instead of copying every field into a map.
type bindings struct {
	names []string
	args  []project.Scalar
}

func (v *bindings) ResolveName(name string) (any, bool) {
	// At most eight declared names, no parent or computed bindings.
	if i := slices.Index(v.names, name); i >= 0 && i < len(v.args) {
		return v.args[i].Value, true
	}
	return nil, false
}

func (*bindings) Parent() cel.Activation { return nil }

func (p *Policy) Start() *Job { return &Job{policy: p, vars: bindings{names: p.names}} }

func (j *Job) Decide(args []project.Scalar) (bool, error) {
	p := j.policy
	if len(args) != len(p.names) {
		return false, ErrEvaluation
	}
	for i, s := range args {
		switch s.Value.(type) {
		case int64:
			if p.boolean[i] {
				return false, ErrEvaluation
			}
		case bool:
			if !p.boolean[i] {
				return false, ErrEvaluation
			}
		default:
			return false, ErrEvaluation
		}
	}
	j.vars.args = args
	out, _, err := p.program.Eval(&j.vars)
	j.vars.args = nil
	answer, ok := out.(types.Bool)
	if err != nil || !ok {
		return false, ErrEvaluation
	}
	return bool(answer), nil
}
