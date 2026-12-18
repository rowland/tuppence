package ir

import "github.com/rowland/tuppence/tup/ast"

// The parsed-call walk visits arguments before their consumer. Reuse the
// exact published child, never a second lowering of its array expressions.
func (p IndexedProgram) nestedArrayArgument(scope ScopeID, node ast.Expression) (CallArgument, bool) {
	return p.nestedCallArgument(scope, node, false)
}

func (p IndexedProgram) nestedCallArgument(scope ScopeID, node ast.Expression, scalar bool) (CallArgument, bool) {
	span := parsedFunctionOriginNode(node, p.SourceFiles).Primary
	if !span.Valid() {
		return CallArgument{}, false
	}
	for i := len(p.Calls) - 1; i >= 0; i-- {
		child := p.Calls[i]
		if child.Scope != scope || child.Origin.Primary != span {
			continue
		}
		result, _ := p.resolvedCallResult(child, scalar)
		ok := result.Valid()
		// Concrete constructors are recorded before their parent. Reuse the
		// selected return type instead of rechecking shorthand arguments.
		if !ok && !child.Curry && child.Name == "new" && child.Qualifier != "" {
			if ids := p.FindCallCandidates(child); len(ids) == 1 {
				if fn, found := p.Functions.Find(ids[0]); found && !fn.Generic && fn.Result.Valid() {
					return CallArgument{Type: fn.Result}, true
				}
			}
		}
		if !ok {
			return CallArgument{}, false
		}
		return CallArgument{Type: result, FromCall: child.ID}, true
	}
	return CallArgument{}, false
}

// Only concrete completed calls are values here. A scalar result still
// needs an edge when the child consumes an array, e.g. next(size([x])).
func (p IndexedProgram) arrayCallResult(child CallExpr) (TypeID, bool) {
	id, _ := p.resolvedArrayCall(child)
	return id, id.Valid()
}

// The second result indicates an unresolved signature worth revisiting,
// not an ambiguous, curried or otherwise unsupported expression.
func (p IndexedProgram) resolvedArrayCall(child CallExpr) (id TypeID, pending bool) {
	return p.resolvedCallResult(child, false)
}

func (p IndexedProgram) resolvedCallResult(child CallExpr, scalar bool) (id TypeID, pending bool) {
	if child.Curry || child.Indexed != nil || child.DeferredOwner.Valid() {
		return 0, false
	}
	if child.Indirect != nil {
		return child.Indirect.Result, false
	}
	candidates := p.FindCallCandidatesWithResolution(child)
	if candidates.OverloadAmbiguity != nil || len(candidates.Functions) != 1 {
		return 0, false
	}
	fn, ok := p.Functions.Find(candidates.Functions[0])
	if ok && fn.ResultPending {
		return 0, true
	}
	if !ok || !fn.Result.Valid() {
		return 0, false
	}
	if fn.Generic {
		result, found := p.genericArrayResult(child, fn, candidates)
		if !found {
			return 0, false
		}
		return result, false
	}
	if scalar && p.straightLineSignature(fn) && p.checkedScalar(fn.Result) {
		return fn.Result, false
	}
	if t, ok := p.findType(fn.Result); ok && (t.Kind == TypeArray || p.isArrayUnion(fn.Result)) {
		return fn.Result, false
	}
	for _, arg := range child.Arguments {
		if arg.Callback != nil || arg.Array != nil || arg.FromCall.Valid() {
			return fn.Result, false
		}
	}
	return 0, false
}

func (p IndexedProgram) validNestedResult(parent, child CallExpr, arg CallArgument, after uint32) bool {
	span := child.Origin.Primary
	if span.Start < after || child.Scope != parent.Scope || span == parent.Origin.Primary || !parent.Origin.Primary.contains(span) {
		return false
	}
	result, _ := p.resolvedCallResult(child, true)
	return result.Valid() && result == arg.Type
}

func (p IndexedProgram) nestedArrayMismatch(call CallExpr) *Diagnostic {
	for _, arg := range call.Arguments {
		if !arg.FromCall.Valid() {
			continue
		}
		if typ, ok := p.Types.Find(arg.Type); ok && (typ.Kind == TypeArray || p.isArrayUnion(arg.Type)) {
			d := parsedCallDiagnostic(call.Origin, "ARRAY_TYPE_MISMATCH", "no applicable overload accepts the nested array result")
			return &d
		}
	}
	return nil
}
