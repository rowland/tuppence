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
				if fn, found := p.findFunction(ids[0]); found && !fn.Generic && fn.Result.Valid() {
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

// The second result identifies an unresolved signature worth revisiting,
// not an ambiguous, curried or otherwise unsupported expression.
func (p IndexedProgram) resolvedArrayCall(child CallExpr) (id TypeID, pending FunctionID) {
	return p.resolvedCallResult(child, false)
}

// Named and inline call values share the same semantic type boundary.
// Declared tuples retain their own identity. Anonymous tuples are interned
// by logical member types and labels. Neither requires executable storage.
func (p IndexedProgram) ordinaryResult(id TypeID) bool {
	t, ok := p.findType(id)
	if !ok || t.Template != nil {
		return false
	}
	return t.Kind == TypeNominal || (t.Kind == TypeTuple || t.Kind == TypeCallable) && p.concreteProjectionType(id, make(map[TypeID]bool))
}

// Knowing a whole union never grants access to an individual alternative.
// The error marker is part of the signature, not a resolved error payload.
func (p IndexedProgram) typedCallValue(id TypeID) bool {
	if p.ordinaryResult(id) {
		return true
	}
	t, ok := p.findType(id)
	return ok && t.Kind == TypeUnion && len(t.Elements) > 0 && !p.isArrayUnion(id) && p.validTypeForGenericOwner(id, 0, map[TypeID]bool{}, false)
}

func (p IndexedProgram) resolvedCallResult(child CallExpr, scalar bool) (id TypeID, pending FunctionID) {
	if !child.completeResultCall() {
		return 0, 0
	}
	if child.Indirect != nil {
		return child.Indirect.Result, 0
	}
	return p.selectedCallResult(child, p.FindCallCandidatesWithResolution(child), scalar)
}

func (child CallExpr) completeResultCall() bool {
	return !child.Curry && child.Indexed == nil && !child.DeferredOwner.Valid()
}

// Consume a completed direct call's existing selection, including private
// selections during diagnostic recovery. Do not replay the producer.
func (p IndexedProgram) selectedCallResult(child CallExpr, candidates CallCandidateResult, scalar bool) (TypeID, FunctionID) {
	if candidates.OverloadAmbiguity != nil || len(candidates.Functions) != 1 {
		return 0, 0
	}
	fn, ok := p.findFunction(candidates.Functions[0])
	if ok && fn.ResultPending {
		return 0, fn.ID
	}
	if !ok || !fn.Result.Valid() {
		return 0, 0
	}
	// Resolve the signature before considering any executable plan. Array-only
	// probes deliberately retain their narrower result rules.
	if fn.Generic {
		result := p.boundCallResult(fn, candidates)
		if t, ok := p.findType(result); ok && (t.Kind == TypeArray || scalar && p.typedCallValue(result)) {
			return result, 0
		}
		return 0, 0
	}
	if scalar && p.typedCallValue(fn.Result) {
		return fn.Result, 0
	}
	if t, ok := p.findType(fn.Result); ok && (t.Kind == TypeArray || p.isArrayUnion(fn.Result)) {
		return fn.Result, 0
	}
	for _, arg := range child.Arguments {
		if arg.Callback != nil || arg.Array != nil || arg.FromCall.Valid() {
			return fn.Result, 0
		}
	}
	return 0, 0
}

// The resolver has already checked applicability at the definition site.
// Never fill an unbound slot from the enclosing consumer or call body.
func (p IndexedProgram) boundCallResult(fn Function, r CallCandidateResult) TypeID {
	return p.resolveBoundResult(fn, r, nil)
}

func (p IndexedProgram) resolveBoundResult(fn Function, r CallCandidateResult, b *tupleBuilder) TypeID {
	if len(r.GenericBindings) != 1 {
		return 0
	}
	bound := r.GenericBindings[0]
	if bound.Candidate != fn.ID || len(bound.TypeArguments) != len(fn.GenericParameters) ||
		len(r.FieldEvidence) != len(fn.FieldRequirements) || len(r.OperationEvidence) != len(fn.Requirements) {
		return 0
	}
	if bound.Deferred {
		// Planning can discharge literal adaptation, but must never supply
		// missing type arguments or turn an open operand into a known one.
		for _, id := range bound.TypeArguments {
			if !id.Valid() {
				return 0
			}
		}
		if !p.genericLiteralBoundary(r.Call) {
			return 0
		}
		plan, ok := p.ResolveCallPlan(r.Call, fn.ID)
		if !ok {
			return 0
		}
		literal := false
		for _, a := range plan.Arguments {
			if a.Adaptation == AdaptLiteral && a.Constructor.Valid() {
				literal = true
			}
		}
		if !literal {
			return 0
		}
	}
	if b == nil {
		b = &tupleBuilder{base: p.Types, extra: new(TypeTable)}
	}
	return p.resultTerm(fn, bound, fn.Result, b, r.Call, 0)
}

func (p IndexedProgram) validNestedResult(parent, child CallExpr, arg CallArgument, after uint32) bool {
	span := child.Origin.Primary
	if parent.CallReceiver && parent.Arguments[0].FromCall == child.ID && span != parent.receiverSpan {
		return false
	}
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
