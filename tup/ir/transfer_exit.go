package ir

import (
	"maps"

	"github.com/rowland/tuppence/tup/ast"
)

// Only the non-final operands of || are truth-tested. A terminal try
// narrows the final success, while its errors leave by the same return.
type terminalExit struct {
	returnValue
	rest      []returnValue
	propagate bool
}

// Apply the argument-plan boundary to consumers and producers, even when
// short-circuiting or an early return prevents selection. Type.new(...)
// is a constructor like Type(...); a value-qualified new is not.
func ordinaryArgumentCall(node ast.Node) (*ast.FunctionCall, bool) {
	call, ok := node.(*ast.FunctionCall)
	if !ok || call == nil || call.FunctionBlock != nil || call.Arguments == nil || call.Arguments.PartialApplication {
		return nil, false
	}
	_, name, valid := parsedCallExpressionHead(call.Function)
	if head, ok := call.Function.(*ast.MemberAccess); valid && ok && name == "new" {
		if _, owned := parsedCallTypeOwnerQualifier(head.Object); owned {
			return nil, false
		}
	}
	return call, valid
}

func simpleExitCall(node ast.Node) bool {
	call, ok := node.(*ast.FunctionCall)
	if !ok || call == nil || call.FunctionBlock != nil {
		return false
	}
	_, _, simple := parsedCallExpressionHead(call.Function)
	visitArgumentExpressions(call.Arguments, func(e ast.Expression) {
		if parsedBareName(e) == "" {
			simple = false
		}
	})
	return simple
}

// A try takes a full expression. Descend only through terminal positions;
// a try inside a tested operand would have a different continuation.
func transferOperands(tail ast.Expression) ([]ast.Expression, bool) {
	var operands []ast.Expression
	propagate := false
	for {
		switch n := tail.(type) {
		case *ast.TryExpression:
			if n == nil {
				return nil, false
			}
			propagate = true
			tail = n.Expression
		case *ast.LogicalOrExpression:
			if n == nil || len(n.Operands) < 2 {
				return nil, false
			}
			last := len(n.Operands) - 1
			operands = append(operands, n.Operands[:last]...)
			tail = n.Operands[last]
		default:
			if !propagate && len(operands) == 0 {
				return nil, false
			}
			operands = append(operands, tail)
			for _, e := range operands {
				if parsedBareName(e) == "" && !simpleExitCall(e) {
					return nil, false
				}
			}
			return operands, propagate
		}
	}
}

func exitExpression(expr ast.Expression) ast.Expression {
	if ret, ok := expr.(*ast.ReturnExpression); ok && ret != nil {
		return ret.Expression
	}
	return expr
}

// Discover only transfer leaves reachable through ordinary argument lists.
// The whole tree must qualify: a partial plan would enable unsupported
// children under a conditional, a block or a curried application. The
// ordinary postorder walk owns call selection and producer links at every depth.
type argumentTransfer struct {
	operands  []ast.Expression
	propagate bool
}
type argumentTransfers map[ast.Expression]argumentTransfer

func transferArguments(root ast.Expression) (argumentTransfers, bool) {
	// Standalone bindings and returns already have their own call rules.
	// Restrict only paths that cross an argument boundary.
	if simpleExitCall(root) {
		return nil, true
	}
	var plan argumentTransfers
	var visit func(ast.Expression) bool
	visit = func(expr ast.Expression) bool {
		if parsedBareName(expr) != "" {
			return true
		}
		if ops, propagate := transferOperands(expr); len(ops) > 0 {
			if expr != root {
				for _, op := range ops {
					if _, ok := ordinaryArgumentCall(op); !ok && parsedBareName(op) == "" {
						return false
					}
				}
			}
			if plan == nil {
				plan = make(argumentTransfers)
			}
			plan[expr] = argumentTransfer{ops, propagate}
			return true
		}
		c, valid := ordinaryArgumentCall(expr)
		if !valid {
			return false
		}
		visitArgumentExpressions(c.Arguments, func(e ast.Expression) {
			if valid {
				valid = visit(e)
			}
		})
		return valid
	}
	if !visit(root) {
		return nil, false
	}
	return plan, true
}

// Share eligibility between inference and publication. An ordinary nested
// continuation needs no transfer of its own after a prior binding narrowed it.
// A rejected tail never discards the checks on earlier valid bindings.
func planTransfers(stmts []ast.Statement, tail ast.Expression) (plan argumentTransfers, simple, forward bool) {
	include := func(root ast.Expression) bool {
		args, ok := transferArguments(root)
		if plan == nil {
			plan = args
		} else {
			maps.Copy(plan, args)
		}
		return ok
	}
	for _, stmt := range stmts {
		name, rhs := immutableBinding(stmt)
		if name == nil || !include(rhs) {
			return nil, false, false
		}
	}
	// Terminal transfers already have their own return continuation.
	if ops, _ := transferOperands(tail); len(ops) > 0 {
		return plan, true, true
	}
	ok := include(tail)
	return plan, true, ok && (len(plan) > 0 || len(stmts) == 0 && simpleExitCall(tail))
}

// Bind syntax in source order, even for a short-circuited operand. These
// semantic call sites are not an eager executable schedule.
func (r bodyReads) bindTransfer(operands []ast.Expression, propagate bool, visit func(parsedCallSite)) terminalExit {
	r.consumed = true
	exit := terminalExit{propagate: propagate}
	invalid := false
	for i, expr := range operands {
		var id ExprID
		if r.walk(expr, func(site parsedCallSite) {
			if site.expr == expr {
				site.recorded = &id
			}
			visit(site)
		}, nil) {
			invalid = true
		}
		value := r.returnOperand(expr, id)
		if i == 0 {
			exit.returnValue = value
		} else {
			exit.rest = append(exit.rest, value)
		}
	}
	if invalid {
		return terminalExit{}
	}
	return exit
}

// A transfer operand contributes a value, an early return, or paths to
// both. Only a false non-final member can reach the next operand.
type transferStep struct {
	normal, escaping []TypeID
	more             bool
}

func (p IndexedProgram) transferStep(actual TypeID, tested, propagate bool) (transferStep, bool) {
	src, ok := p.findType(actual)
	if !ok || !p.typedCallValue(actual) || p.errorMarker(src) >= 0 {
		return transferStep{}, false
	}
	if !tested && !propagate {
		return transferStep{normal: []TypeID{actual}}, true
	}
	var step transferStep
	// Retain an intact declared alternative for later exact generic binding.
	// Only a partially filtered alternative needs its surviving leaf types.
	for _, member := range p.unionMembers([]TypeID{actual}, nil) {
		start := len(step.normal)
		leaves := p.valueMembers([]TypeID{member})
		for _, id := range leaves {
			v, ok := p.findType(id)
			if !ok || v.Kind == TypeAny || v.Kind == TypeOpenError {
				return transferStep{}, false
			}
			if tested {
				plan, known := p.PlanTruthTest(id)
				if !known || plan.Mode == TruthRuntime {
					return transferStep{}, false
				}
				step.more = step.more || plan.Mode != TruthTrue
				if plan.Mode == TruthFalse {
					continue
				}
			} else if v.IsError {
				step.escaping = append(step.escaping, id)
				continue
			}
			step.normal = append(step.normal, id)
		}
		if len(leaves) > 1 && len(step.normal)-start == len(leaves) {
			step.normal = append(step.normal[:start], member)
		}
	}
	return step, true
}

// A terminal continuation returns immediately. Both paths must be admitted.
func (p IndexedProgram) checkExitOperand(expected TypeID, exit terminalExit, selected map[ExprID]CallCandidateResult) ([]TypeID, bool, *Diagnostic) {
	if !exit.at.Valid() || !p.typedCallValue(expected) {
		return nil, false, nil
	}
	step, ok := p.transferStep(p.returnType(exit.returnValue, selected), len(exit.rest) > 0, exit.propagate)
	if !ok {
		return nil, false, nil
	}
	values := append(step.normal, step.escaping...)
	for _, id := range values {
		if got, d := p.admitReturn(expected, id, exit.at); !got.Valid() {
			return nil, false, d
		}
	}
	return values, step.more, nil
}

func (exit terminalExit) next() terminalExit {
	exit.returnValue = exit.rest[0]
	exit.rest = exit.rest[1:]
	return exit
}

func (p IndexedProgram) checkTerminal(expected TypeID, exit terminalExit, selected map[ExprID]CallCandidateResult) *Diagnostic {
	for {
		_, more, d := p.checkExitOperand(expected, exit, selected)
		if !more {
			return d
		}
		exit = exit.next()
	}
}
