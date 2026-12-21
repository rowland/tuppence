package ir

// ArrayCallReturn refers to the final expression, after unwrapping return.
// The span distinguishes its producer from other calls of the same type.
type ArrayCallReturn struct {
	Call                      ExprID
	Site                      Span
	declaration               DeclID
	name, qualifier, receiver string
	operands                  [2]string
	reads                     [2]Span
	labels                    [2]relayLabel
	written                   bool
	forward                   *arrayForwardSource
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
		fn.ArrayReturn = &ArrayCallReturn{Call: call.ID, Site: call.Origin.Primary, declaration: fn.Declaration,
			name: call.Name, qualifier: call.Qualifier, receiver: call.Receiver}
		if s := call.arrayShift; s != nil {
			fn.ArrayReturn.operands = [2]string{s.leftName, s.Parameter}
			fn.ArrayReturn.reads = [2]Span{s.Left, s.Right}
			fn.ArrayReturn.written = s.written
			fn.ArrayReturn.labels = relayLabels(call.Arguments)
		}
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

// A terminal update is an ordinary call with two unadapted frame reads.
// Recheck the original operands as well as resolution of the normalized call.
func (p IndexedProgram) validReturnShift(fn Function, call CallExpr) bool {
	s := call.arrayShift
	if s == nil || s.Owner != fn.ID || s.Scope != call.Scope || s.Operator != call.Name ||
		s.Source != (ArrayOperand{}) || !s.validSpans(call.Origin.Primary) ||
		call.Callee.Valid() || call.Indirect != nil || call.Indexed != nil || call.Curry || call.Shorthand ||
		call.Constructed.Valid() || call.DeferredOwner.Valid() || call.Qualifier != "" || len(call.SelectorTypes) != 0 ||
		call.CallReceiver || s.receiver != (call.Receiver != "") || !call.validReceiverSource() ||
		s.receiver && (call.Receiver != s.leftName || call.receiverSpan != s.Left || call.receiverToken.producer.Valid()) ||
		len(call.Arguments) != 2 || relayLabels(call.Arguments) != fn.ArrayReturn.labels {
		return false
	}
	readTypes := [2]TypeID{s.Input, s.Element}
	for i, arg := range call.Arguments {
		arg.Name, arg.Ordinal = "", nil
		if arg != (CallArgument{Type: readTypes[i]}) {
			return false
		}
	}
	labels := fn.ArrayReturn.labels
	if src := fn.ArrayReturn.forward; src != nil && (src.labels != labels || src.operands != fn.ArrayReturn.operands) {
		return false
	}
	if s.aliases != nil || fn.relayAliases != nil {
		if s.aliases == nil || fn.ArrayReturn.forward == nil || s.aliases.source.site != call.Origin.Primary || s.aliases.source.labels != labels {
			return false
		}
	} else {
		left := namedParameterIndex(fn.Parameters, s.leftName)
		if left < 0 || fn.Parameters[left].Rest || fn.Parameters[left].Type != s.Input || s.Left.End-s.Left.Start != uint32(len(s.leftName)) {
			return false
		}
	}
	if labels != ([2]relayLabel{}) || s.aliases != nil {
		if !s.written && labels != ([2]relayLabel{}) || !p.arrayInsertionSignature(fn) || !s.relayParameters(fn) || p.parameterShadowsHead(s.Scope, fn.ID, s.Operator) {
			return false
		}
		array, _ := p.findType(fn.Parameters[0].Type)
		callee, result := p.resolveRelayFrame(s, call.Origin.Primary, labels, array)
		return callee.Valid() && callee == s.Callee && result == s.Result
	}
	callee, result, _ := p.shiftResult(fn, s, call.Origin)
	return callee.Valid() && callee == s.Callee && result == s.Result && p.sameArrayShape(result, fn.Result)
}

func (p IndexedProgram) validArrayCallReturn(fn Function, scope ScopeID, end uint32) bool {
	call, ok := p.arrayReturnSite(fn, scope, end)
	if !ok {
		return false
	}
	if fn.relayAliases != nil {
		// Unlike ordinary calls this return was only admitted as a whole
		// forwarding body, including its selected provider and alias chain.
		_, valid := p.concreteArrayForward(fn, fn.Result)
		return valid
	}
	if call.arrayShift != nil {
		return p.validReturnShift(fn, call)
	}
	id, ok := p.arrayCallResult(call)
	return ok && (id == fn.arrayTailType() || p.sameArrayShape(id, fn.arrayTailType()))
}

func (p IndexedProgram) arrayReturnSite(fn Function, scope ScopeID, end uint32) (CallExpr, bool) {
	ret := fn.ArrayReturn
	if fn.Generic || fn.ResultPending || fn.ReturnedArray != 0 || fn.BodyArray != nil || fn.BodyTuple != nil || fn.BodyReference.Valid() || fn.BodyCall.Valid() || fn.BodyConstructor.Valid() {
		return CallExpr{}, false
	}
	if ret.declaration != fn.Declaration || !ret.Site.Valid() || ret.Site.Start < end || !fn.Origin.Primary.contains(ret.Site) {
		return CallExpr{}, false
	}
	for _, transfer := range fn.ArrayTransfers {
		if transfer.Site.End > ret.Site.Start {
			return CallExpr{}, false
		}
	}
	if inner, ok := p.functionBodyScope(fn.ID); ok {
		scope = inner
	}
	call, ok := p.findCall(ret.Call)
	var operands [2]string
	var reads [2]Span
	if s := call.arrayShift; s != nil {
		operands = [2]string{s.leftName, s.Parameter}
		reads = [2]Span{s.Left, s.Right}
	}
	return call, ok && ret.operands == operands && ret.reads == reads && ret.written == (call.arrayShift != nil && call.arrayShift.written) &&
		call.Scope == scope && call.Origin.Primary == ret.Site && call.Name == ret.name &&
		call.Qualifier == ret.qualifier && call.Receiver == ret.receiver
}
