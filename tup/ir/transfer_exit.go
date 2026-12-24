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

func simpleExitPrefix(stmts []ast.Statement) bool {
	for _, stmt := range stmts {
		name, rhs := immutableBinding(stmt)
		if name == nil || parsedBareName(rhs) == "" && !simpleExitCall(rhs) {
			return false
		}
	}
	return true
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

// Consume one reachable operand. The final operand contributes its value
// unchanged (including errors) unless explicitly narrowed by terminal try.
func (p IndexedProgram) checkExitOperand(expected TypeID, exit terminalExit, selected map[ExprID]CallCandidateResult) ([]TypeID, bool, *Diagnostic) {
	actual := p.returnType(exit.returnValue, selected)
	src, ok := p.findType(actual)
	if !ok || !exit.at.Valid() || !p.typedCallValue(expected) || !p.typedCallValue(actual) || p.errorMarker(src) >= 0 {
		return nil, false, nil
	}
	if len(exit.rest) == 0 && !exit.propagate {
		id, d := p.admitReturn(expected, actual, exit.at)
		if !id.Valid() {
			return nil, false, d
		}
		return []TypeID{id}, false, nil
	}
	ids := p.valueMembers([]TypeID{actual})
	var out []TypeID
	useFallback := false
	for _, id := range ids {
		v, ok := p.findType(id)
		if !ok || v.Kind == TypeAny || v.Kind == TypeOpenError {
			return nil, false, nil
		}
		if len(exit.rest) > 0 {
			plan, known := p.PlanTruthTest(id)
			if !known || plan.Mode == TruthRuntime {
				return nil, false, nil
			}
			useFallback = useFallback || plan.Mode != TruthTrue
			if plan.Mode == TruthFalse {
				continue
			}
		}
		// At a terminal try, errors return immediately and every non-error
		// continues straight to the same return. Neither path discards false values.
		got, d := p.admitReturn(expected, id, exit.at)
		if !got.Valid() {
			return nil, false, d
		}
		out = append(out, got)
	}
	return out, useFallback, nil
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
