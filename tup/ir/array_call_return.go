package ir

// ArrayCallReturn refers to the final expression, after unwrapping return.
// The span distinguishes its producer from other calls of the same type.
type ArrayCallReturn struct {
	Call                      ExprID
	Site                      Span
	name, qualifier, receiver string
}

type pendingArrayReturn struct {
	owner FunctionID
	index int
	// Diagnostic-only alternative for discarded scalar guard probes.
	guardCallee FunctionID
	site        Span
}

func (p *IndexedProgram) arrayCallMismatch(origin Origin) {
	p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(origin, "ARRAY_TYPE_MISMATCH", "array call does not match the function result type"))
}

// Publish known results immediately so later consumers can use them. Retry
// only edges to pending signatures, never the expressions that produced them.
func (p *IndexedProgram) checkArrayReturnCall(item pendingArrayReturn) (pending FunctionID) {
	if item.guardCallee.Valid() {
		fn, ok := p.Functions.Find(item.guardCallee)
		if ok && fn.ResultPending {
			return fn.ID
		}
		if t, found := p.Types.Find(fn.Result); ok && found && t.Kind == TypeArray {
			p.arrayCallMismatch(Origin{Primary: item.site})
		}
		return 0
	}
	call := p.Calls[item.index]
	id, pending := p.resolvedArrayCall(call)
	if pending.Valid() {
		return pending
	}
	owner, _ := p.Functions.Find(item.owner)
	if !id.Valid() {
		if owner.DeclaredArrayUnion && len(p.FindCallCandidates(call)) == 1 {
			p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(call.Origin, "ARRAY_TYPE_MISMATCH", "expected an array-valued call in the declared union"))
		}
		return 0
	}
	typ, ok := p.Types.Find(id)
	if owner.DeclaredArrayUnion {
		if !p.acceptsArrayExit(owner, id) {
			p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(call.Origin, "ARRAY_TYPE_MISMATCH", "call result is outside the declared array union"))
			return 0
		}
	} else if p.isArrayUnion(id) {
		if t, ok := p.Types.Find(owner.arrayTailType()); ok && t.Kind == TypeArray {
			p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(call.Origin, "ARRAY_TYPE_MISMATCH", "not all call results match the declared array type"))
		}
		return 0
	}
	if !ok || typ.Kind != TypeArray && !owner.DeclaredArrayUnion {
		return 0
	}
	for i := range p.Functions {
		fn := &p.Functions[i]
		if fn.ID != item.owner {
			continue
		}
		if fn.DeclaredArrayUnion {
			fn.ArrayTail = id
		} else if fn.ResultPending {
			fn.Result = id
			fn.ResultPending = false
		} else if !p.sameArrayShape(fn.arrayTailType(), id) {
			p.arrayCallMismatch(call.Origin)
			break
		}
		fn.ArrayReturn = &ArrayCallReturn{Call: call.ID, Site: call.Origin.Primary, name: call.Name, qualifier: call.Qualifier, receiver: call.Receiver}
		break
	}
	return 0
}

func (p *IndexedProgram) resolveArrayReturns(work []pendingArrayReturn) {
	for len(work) > 0 {
		remaining := work[:0]
		for _, item := range work {
			if p.checkArrayReturnCall(item).Valid() {
				remaining = append(remaining, item)
			}
		}
		if len(remaining) == len(work) {
			return
		} // Unanchored cycle or unsupported body.
		work = remaining
	}
}

func (p IndexedProgram) validArrayReturnReceiver(fn Function, call CallExpr) bool {
	if fn.ArrayReturn == nil || fn.ArrayReturn.Call != call.ID || call.receiverToken == nil || call.receiverToken.producer.Valid() || len(call.Arguments) != 2 {
		return false
	}
	array, _ := p.findType(call.Arguments[0].Type)
	_, result, _ := p.resolveArrayShift(call, array)
	return p.sameArrayShape(result, fn.Result)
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
	if !ok || call.Scope != scope || call.Origin.Primary != ret.Site || call.Name != ret.name || call.Qualifier != ret.qualifier || call.Receiver != ret.receiver {
		return false
	}
	id, ok := p.arrayCallResult(call)
	return ok && (id == fn.arrayTailType() || p.sameArrayShape(id, fn.arrayTailType()))
}
