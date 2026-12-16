package ir

// ArrayCallReturn refers to the final expression, after unwrapping return.
// The span distinguishes its producer from other calls of the same type.
type ArrayCallReturn struct {
	Call ExprID
	Site Span
}

type pendingArrayReturn struct {
	owner FunctionID
	index int
}

// Publish known results immediately so later consumers can use them. Retry
// only edges to pending signatures, never the expressions that produced them.
func (p *IndexedProgram) checkArrayReturnCall(item pendingArrayReturn) (pending bool) {
	call := p.Calls[item.index]
	id, pending := p.resolvedArrayCall(call)
	if !id.Valid() {
		return pending
	}
	typ, ok := p.Types.Find(id)
	if p.isArrayUnion(id) {
		owner, _ := p.Functions.Find(item.owner)
		if t, ok := p.Types.Find(owner.arrayTailType()); ok && t.Kind == TypeArray {
			p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(call.Origin, "ARRAY_TYPE_MISMATCH", "not all call results match the declared array type"))
		}
		return false
	}
	if !ok || typ.Kind != TypeArray {
		return false
	}
	for i := range p.Functions {
		fn := &p.Functions[i]
		if fn.ID != item.owner {
			continue
		}
		if fn.ResultPending {
			fn.Result = id
			fn.ResultPending = false
		} else if !p.sameArrayShape(fn.arrayTailType(), id) {
			p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(call.Origin, "ARRAY_TYPE_MISMATCH", "array call does not match the function result type"))
			break
		}
		fn.ArrayReturn = &ArrayCallReturn{Call: call.ID, Site: call.Origin.Primary}
		break
	}
	return false
}

func (p *IndexedProgram) resolveArrayReturns(work []pendingArrayReturn) {
	for len(work) > 0 {
		remaining := work[:0]
		for _, item := range work {
			if p.checkArrayReturnCall(item) {
				remaining = append(remaining, item)
			}
		}
		if len(remaining) == len(work) {
			return
		} // Unanchored cycle or unsupported body.
		work = remaining
	}
}

func (p IndexedProgram) validArrayCallReturn(fn Function, scope ScopeID, end uint32) bool {
	ret := fn.ArrayReturn
	if fn.Generic || fn.ResultPending || fn.ReturnedArray != 0 || fn.BodyArray != nil || fn.BodyTuple != nil || fn.BodyReference.Valid() || fn.BodyCall.Valid() || fn.BodyConstructor.Valid() {
		return false
	}
	if !ret.Site.Valid() || ret.Site.Start < end || !fn.Origin.Primary.contains(ret.Site) {
		return false
	}
	for _, transfer := range fn.ArrayTransfers {
		if transfer.Site.End > ret.Site.Start {
			return false
		}
	}
	if inner, ok := p.functionBodyScope(fn.ID); ok {
		scope = inner
	}
	call, ok := p.Calls.Find(ret.Call)
	if !ok || call.Scope != scope || call.Origin.Primary != ret.Site {
		return false
	}
	id, ok := p.arrayCallResult(call)
	return ok && p.sameArrayShape(id, fn.arrayTailType())
}
