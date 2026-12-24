package ir

import "github.com/rowland/tuppence/tup/ast"

// These terminal forms have no continuation beyond the return. Keep the
// transfer only until both inference and ordinary return checking finish.
type exitMode uint8

const (
	forwardExit exitMode = iota
	tryExit
	fallbackExit
)

type terminalExit struct {
	returnValue
	mode     exitMode
	fallback returnValue
}

func exitCall(node ast.Node) (*ast.FunctionCall, exitMode, ast.Expression) {
	mode := forwardExit
	var fallback ast.Expression
	switch n := node.(type) {
	case *ast.TryExpression:
		mode = tryExit
		node = n.Expression
	case *ast.LogicalOrExpression:
		if len(n.Operands) != 2 || parsedBareName(n.Operands[1]) == "" {
			return nil, forwardExit, nil
		}
		mode = fallbackExit
		node = n.Operands[0]
		fallback = n.Operands[1]
	}
	call, ok := node.(*ast.FunctionCall)
	if !ok || call == nil || call.FunctionBlock != nil {
		return nil, forwardExit, nil
	}
	_, _, simple := parsedCallExpressionHead(call.Function)
	visitArgumentExpressions(call.Arguments, func(e ast.Expression) {
		if parsedBareName(e) == "" {
			simple = false
		}
	})
	if !simple {
		return nil, forwardExit, nil
	}
	return call, mode, fallback
}

// Split the selected call's result, not the written signature or the set
// of calls seen in the body. Only the true path of || keeps its input.
func (p IndexedProgram) checkTerminal(expected TypeID, exit terminalExit, selected map[ExprID]CallCandidateResult) ([]TypeID, *Diagnostic) {
	if exit.mode == forwardExit {
		id, d := p.checkReturnValue(expected, exit.returnValue, selected)
		if !id.Valid() {
			return nil, d
		}
		return []TypeID{id}, nil
	}
	actual := p.returnType(exit.returnValue, selected)
	src, ok := p.findType(actual)
	if !ok || !exit.at.Valid() || !p.typedCallValue(expected) || !p.typedCallValue(actual) || p.errorMarker(src) >= 0 {
		return nil, nil
	}
	ids := p.valueMembers([]TypeID{actual})
	var out []TypeID
	useFallback := false
	for _, id := range ids {
		v, ok := p.findType(id)
		if !ok || v.Kind == TypeAny || v.Kind == TypeOpenError {
			return nil, nil
		}
		if exit.mode == fallbackExit {
			plan, known := p.PlanTruthTest(id)
			if !known || plan.Mode == TruthRuntime {
				return nil, nil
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
			return nil, d
		}
		out = append(out, got)
	}
	if useFallback {
		got, d := p.checkReturnValue(expected, exit.fallback, nil)
		if !got.Valid() {
			return nil, d
		}
		out = append(out, got)
	}
	return out, nil
}
