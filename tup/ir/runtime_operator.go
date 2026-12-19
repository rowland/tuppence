package ir

import (
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

type runtimeOperators struct {
	p   *IndexedProgram
	fn  *Function
	env templateEnvironment
}

// Give the call collector and checked body the same transient call tree.
// A pair of untyped operands belongs to constant folding, not lexical dispatch.
func (r runtimeOperators) expression(expr ast.Expression) ast.Expression {
	var name string
	var left, right ast.Expression
	var pos ast.BaseNode
	switch n := expr.(type) {
	case *ast.FunctionCall:
		return r.call(n)
	case *ast.MulDivExpression:
		if n == nil || n.Source == nil || n.StartOffset < 0 || n.Length <= 0 {
			return expr
		}
		name = map[ast.MulDivOp]string{ast.OpMul: "mul", ast.OpDiv: "div", ast.OpMod: "mod"}[n.Operator]
		left, right, pos = n.Left, n.Right, n.BaseNode
	case *ast.AddSubExpression:
		op, ok := lowerParsedAddSub(n, r.p.SourceFiles)
		if !ok {
			return expr
		}
		name, left, right, pos = op.Name, n.Left, n.Right, n.BaseNode
	default:
		return expr
	}
	if name == "" {
		return expr
	}
	left = r.expression(left)
	right = r.expression(right)
	typed := func(e ast.Expression) bool {
		if _, ok := e.(*ast.FunctionCall); ok {
			return true
		}
		name := parsedCallArgumentValueName(e)
		if local, ok := r.env[name]; ok {
			return local.owner == r.fn.ID && local.computed.Valid()
		}
		i := namedParameterIndex(r.fn.Parameters, name)
		return i >= 0 && r.p.checkedScalar(r.fn.Parameters[i].Type)
	}
	if !typed(left) && !typed(right) {
		return expr
	}
	args := ast.NewArguments([]*ast.Argument{ast.NewArgument(left, false), ast.NewArgument(right, false)})
	head := ast.NewFunctionIdentifier(name, nil, 0, 0)
	call := ast.NewFunctionCall(head, nil, ast.NewFunctionArguments(args, nil, false), nil)
	call.SetPos(pos.Source, pos.StartOffset, pos.Length)
	return call
}

// Copy only argument paths containing operators. Parsed nodes are shared by
// other analyses, and named arguments must retain their source order.
func (r runtimeOperators) call(n *ast.FunctionCall) *ast.FunctionCall {
	if n == nil || n.Arguments == nil || n.FunctionBlock != nil {
		return n
	}
	args := *n.Arguments
	if a := args.Args; a != nil {
		for i, arg := range a.Args {
			if arg == nil {
				continue
			}
			if e := r.expression(arg.Expr); e != arg.Expr {
				if args.Args == a {
					copyArgs := *a
					copyArgs.Args = slices.Clone(a.Args)
					args.Args = &copyArgs
				}
				item := *arg
				item.Expr = e
				args.Args.Args[i] = &item
			}
		}
	}
	if a := args.LabeledArgs; a != nil {
		for i, label := range a.Args {
			if label == nil || label.Argument == nil {
				continue
			}
			if e := r.expression(label.Argument.Expr); e != label.Argument.Expr {
				if args.LabeledArgs == a {
					copyArgs := *a
					copyArgs.Args = slices.Clone(a.Args)
					args.LabeledArgs = &copyArgs
				}
				l, item := *label, *label.Argument
				item.Expr = e
				l.Argument = &item
				args.LabeledArgs.Args[i] = &l
			}
		}
	}
	if args.Args == n.Arguments.Args && args.LabeledArgs == n.Arguments.LabeledArgs {
		return n
	}
	c := *n
	c.Arguments = &args
	return &c
}
