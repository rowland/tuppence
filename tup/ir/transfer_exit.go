package ir

import "github.com/rowland/tuppence/tup/ast"

// Only the non-final operands of || are truth-tested. A terminal try
// narrows the final success, while its errors leave by the same return.
type terminalExit struct {
	returnValue
	rest      []returnValue
	propagate bool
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

// Identify a direct consumer without admitting transfers inside a tested
// call: those would need a separate, conditional escape path.
func transferCall(expr ast.Expression) bool {
	c, ok := expr.(*ast.FunctionCall)
	if !ok || c == nil || c.FunctionBlock != nil || c.Arguments == nil || c.Arguments.PartialApplication {
		return false
	}
	_, _, simple := parsedCallExpressionHead(c.Function)
	found := false
	visitArgumentExpressions(c.Arguments, func(e ast.Expression) {
		if parsedBareName(e) != "" || simpleExitCall(e) {
			return
		}
		if ops, _ := transferOperands(e); len(ops) > 0 {
			found = true
		} else {
			simple = false
		}
	})
	return simple && found
}

// Include only immutable, straight-line prefixes. A transfer initializer
// also permits an ordinary continuation (a read or a direct call).
func exitPrefix(stmts []ast.Statement) (simple, transfers bool) {
	for _, stmt := range stmts {
		name, rhs := immutableBinding(stmt)
		if name == nil {
			return false, false
		}
		if parsedBareName(rhs) != "" || simpleExitCall(rhs) {
			continue
		}
		if ops, _ := transferOperands(rhs); len(ops) == 0 && !transferCall(rhs) {
			return false, false
		}
		transfers = true
	}
	return true, transfers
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
