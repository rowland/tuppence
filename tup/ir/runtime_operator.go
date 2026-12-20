package ir

import (
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

type runtimeOperators struct {
	p     *IndexedProgram
	fn    *Function
	env   templateEnvironment
	scope ScopeID
}

// Give the call collector and checked body the same transient call tree.
// Untyped integer pairs belong to folding. String addition needs lexical
// dispatch even for two literals; leave both untouched for call adaptation.
func (r runtimeOperators) expression(expr ast.Expression) ast.Expression {
	addition := false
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
		addition = n.Operator == ast.OpAdd
	default:
		return expr
	}
	if name == "" {
		return expr
	}
	left = r.expression(left)
	right = r.expression(right)
	dispatch := func(e ast.Expression) bool {
		if _, ok := e.(*ast.StringLiteral); addition && ok {
			return true
		}
		if _, ok := e.(*ast.FunctionCall); ok {
			return true
		}
		if branch, ok := e.(*ast.IfExpression); ok {
			// A choice defaults independently, even beside another choice or
			// an untyped literal. The argument checker proves its actual type.
			local := r.env[parsedCallArgumentValueName(choiceCondition(branch))]
			return local.owner == r.fn.ID
		}
		name := parsedCallArgumentValueName(e)
		if local, ok := r.env[name]; ok {
			_, text := local.Initializer.(*ast.StringLiteral)
			return local.owner == r.fn.ID && (local.computed.Valid() || addition && text)
		}
		i := namedParameterIndex(r.fn.Parameters, name)
		if i < 0 {
			return false
		}
		id := r.fn.Parameters[i].Type
		return r.p.checkedScalar(id) || addition && r.p.checkedString(r.scope, id)
	}
	if !dispatch(left) && !dispatch(right) {
		return expr
	}
	return operatorCall(name, left, right, pos)
}

func operatorCall(name string, left, right ast.Expression, pos ast.BaseNode) *ast.FunctionCall {
	args := ast.NewArguments([]*ast.Argument{ast.NewArgument(left, false), ast.NewArgument(right, false)})
	head := ast.NewFunctionIdentifier(name, nil, 0, 0)
	call := ast.NewFunctionCall(head, nil, ast.NewFunctionArguments(args, nil, false), nil)
	call.SetPos(pos.Source, pos.StartOffset, pos.Length)
	return call
}

// A comparison has no parser span. Use the written operands, not the
// assignment, as the origin of its ordinary lexical call.
func (r runtimeOperators) initializer(bind *ast.Assignment) ast.Expression {
	id, rhs := immutableBinding(bind)
	cmp, ok := rhs.(*ast.RelationalComparison)
	if !ok || cmp == nil || id == nil || id.Source == nil || nilBodyNode(cmp.Left) || nilBodyNode(cmp.Right) {
		return r.expression(bind.Right)
	}
	name := comparisonName(cmp.Operator)
	start, end := cmp.Left.Pos(), cmp.Right.End()
	if name == "" || start.Filename != id.Source.Filename || end.Filename != start.Filename || end.Offset <= start.Offset {
		return rhs
	}
	return operatorCall(name, cmp.Left, cmp.Right, ast.BaseNode{Source: id.Source, StartOffset: int32(start.Offset), Length: int32(end.Offset - start.Offset)})
}

// Preserve the distinction erased by lexical lookup for both saved and
// directly tested comparisons. Do not mark the declaration or the call table.
func (op *BodyOperation) recordComparison(cmp *ast.RelationalComparison) {
	if cmp != nil && cmp.Operator == ast.OpNeq {
		op.inverted = op.Call
	}
}

func comparisonName(op ast.RelOp) string {
	return map[ast.RelOp]string{ast.OpLt: "lt?", ast.OpGt: "gt?", ast.OpEq: "eq?", ast.OpNeq: "eq?"}[op]
}

// Diagnose a saved comparison only when the real literal has no applicable
// overload and fixing that slot to the other operand's lexical Int uniquely
// selects an Int comparison. Never publish the diagnostic probe as a call.
func (p *IndexedProgram) comparisonRange(call CallExpr, node *ast.RelationalComparison) *Diagnostic {
	if len(call.Arguments) != 2 {
		return nil
	}
	for i, arg := range call.Arguments {
		if arg.IntegerLiteral == nil || arg.LiteralApplicability.Allows(arg.LiteralNegated, StorageI64) {
			continue
		}
		expr := [2]ast.Expression{node.Left, node.Right}[i]
		integer, ok := p.ResolveTypeName(call.Scope, "Int")
		if !ok || !p.checkedScalar(integer) || call.Arguments[1-i].Type != integer {
			return nil
		}
		at := parsedFunctionOriginNode(expr, p.SourceFiles)
		if !signedInteger(expr) && !slices.ContainsFunc(call.LocalTemplates, func(u LocalTemplateUse) bool {
			return u.Argument == i && u.Use == at.Primary && u.Name == parsedCallArgumentValueName(expr) && u.valid(call)
		}) {
			return nil
		}
		trial := p.callLiteralProbe(call)
		if matches := trial.FindCallCandidates(call); len(matches) != 0 {
			// Materialize only the viable providers, not unrelated peers.
			for _, id := range matches {
				if fn, found := p.findFunction(id); found && !fn.Generic {
					p.provideCallLiterals(call, fn.Parameters)
				}
			}
			return nil
		}
		call.Arguments = slices.Clone(call.Arguments)
		call.Arguments[i] = CallArgument{Type: integer}
		// Both probe operands are now typed; neither instantiates a template.
		call.LocalTemplates = nil
		fn, ok := p.checkedTarget(p.FindCallCandidatesWithResolution(call))
		if !ok || len(fn.Parameters) != 2 || fn.Parameters[0].Type != integer || fn.Parameters[1].Type != integer {
			return nil
		}
		d := parsedCallDiagnostic(at, "BODY_INTEGER_RANGE", "comparison integer is outside the signed 64-bit range")
		return &d
	}
	return nil
}

// Copy only argument paths containing operators. Parsed nodes are shared by
// other analyses, and named arguments must retain their source order.
func (r runtimeOperators) call(n *ast.FunctionCall) *ast.FunctionCall {
	if n == nil || n.Arguments == nil || n.FunctionBlock != nil {
		return n
	}
	args := *n.Arguments
	// An operator receiver becomes a call result only after lowering.
	if head, ok := n.Function.(*ast.MemberAccess); ok && head != nil {
		receiver, _ := head.Object.(ast.Expression)
		if lowered := r.expression(receiver); lowered != receiver {
			member := *head
			member.Object = lowered
			copyCall := *n
			copyCall.Function = &member
			n = &copyCall
		}
	}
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
