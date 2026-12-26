package ir

import (
	"reflect"
	"slices"
)

// StringForward reports whether an ordinary concrete body returns a call
// producing its lexical String. The callee's own body is checked separately
// when scheduled; a matching signature alone does not make it executable.
func (p IndexedProgram) StringForward(id FunctionID) bool {
	fn, ok := p.findFunction(id)
	b := fn.StraightLine
	if !ok || fn.Generic || fn.ResultPending || fn.Conditional != nil || b == nil ||
		b.Unsupported.Valid() || b.Result <= 0 || b.Result != len(b.Operations) ||
		!p.checkedString(b.Scope, fn.Result) {
		return false
	}
	op := b.Operations[b.Result-1]
	target, ok := p.findFunction(op.Plan.Function)
	if !op.Call.Valid() || !ok || target.Generic && target.loop == nil || target.Result != fn.Result || op.Plan.Rest != nil || !p.validCheckedBody(fn) {
		return false
	}
	if len(op.Plan.Defaults) != 0 {
		_, ok := p.IntegerDefaults(op)
		return ok
	}
	return len(op.Plan.Arguments) == len(target.Parameters)
}

// Recheck the stored links against the completed snapshot. Syntax and the
// original bytes are not available here; those belong to the source boundary.
func (p IndexedProgram) validCheckedBody(fn Function) bool {
	b := fn.StraightLine
	if fn.Generic {
		var ok bool
		fn, ok = p.integerConstruction(fn, nil)
		if !ok {
			return false
		}
	}
	if !p.validCheckedBodyStructure(fn, b) {
		return false
	}
	for _, op := range b.Operations {
		if !op.Call.Valid() {
			continue
		}
		if !p.validBodyCall(op) {
			return false
		}
	}
	return slices.Equal(b.namedOperands, b.collectNamedOperands()) && b.effectError(fn.Effect) == nil && b.unusedError() == nil
}

func (p IndexedProgram) validBodyCall(op BodyOperation) bool {
	resolved := op
	return p.resolveBodyCall(&resolved) && resolved.Result == op.Result && resolved.Effect == op.Effect && reflect.DeepEqual(resolved.Plan, op.Plan)
}

func (p IndexedProgram) resolveBodyCall(op *BodyOperation) bool {
	call, ok := p.findCall(op.Call)
	if !ok {
		return false
	}
	r := p.FindCallCandidatesWithResolution(call)
	f, ok := p.checkedTarget(r)
	if !ok {
		return false
	}
	plan, ok := p.ResolveCallPlan(r.Call, f.ID)
	if !ok {
		return false
	}
	op.Plan, op.Result, op.Effect = plan, f.Result, f.Effect
	return true
}

func (p IndexedProgram) validCheckedBodyStructure(fn Function, b *CheckedBody) bool {
	decl, ok := p.findDeclaration(fn.Declaration)
	if !ok || b.Owner != fn.ID || fn.GeneratedConstructor || !p.straightLineSignature(fn) {
		return false
	}
	entry := decl.Scope == ScopeID(p.PrimaryModule) && decl.Name == "main"
	if entry != b.isEntry() {
		return false
	}
	scope, found := p.functionBodyScope(fn.ID)
	if !found {
		scope = decl.Scope
	}
	if b.Scope != scope {
		return false
	}
	owner := fn.Origin.Primary
	if (b.fallbackStart != 0 || b.fallback != nil) && !p.validFallback(fn, b) {
		return false
	}
	if b.UnsupportedCall.Valid() {
		call, ok := p.findCall(b.UnsupportedCall)
		if !ok || call.Scope != b.Scope || call.Origin.Primary != b.Unsupported {
			return false
		}
	}
	if b.Unsupported != (Span{}) {
		return !b.BareReturn && b.Unsupported.Valid() && owner.contains(b.Unsupported) && b.Unsupported.Start < b.Unsupported.End && b.Result == 0 && len(b.Operations) == 0 && len(b.aliases) == 0
	}
	if b.BareReturn {
		if !b.allowsBareReturn(fn) || b.Result != 0 {
			return false
		}
	} else if b.Result == 0 || b.Result != len(b.Operations) {
		return false
	}
	return p.validBodyOperations(fn, b, owner)
}

func (p IndexedProgram) validBodyOperations(fn Function, b *CheckedBody, owner Span) bool {
	return p.validBodySuffix(fn, b, owner, 0)
}

// A checked prefix contributes visible definitions, not nested argument
// roots or source spans inside the following comparison or return.
func (p IndexedProgram) validBodySuffix(fn Function, b *CheckedBody, owner Span, start int) bool {
	return p.validOperationSequence(fn, b, owner, start, false, nil)
}

func (p IndexedProgram) validOperationSequence(fn Function, b *CheckedBody, owner Span, start int, region bool, slots loopComparisons) bool {
	// Postorder leaves each nested argument's subtree on top of the
	// stack. Consume those roots right-to-left before checking siblings.
	var roots []int
	aliases := b.aliases
	for i := start; i < len(b.Operations); i++ {
		op := b.Operations[i]
		if op.Reserve != nil || op.Shift != nil { // Only carried loop regions own these operations.
			return false
		}
		if op.propagate {
			inferredEntry := fn.ResultPending && b.isEntry()
			if region || !op.Call.Valid() || op.Name != "" || i+1 == b.Result || !inferredEntry && !p.unionResult(fn.Result) {
				return false
			}
			step, ok := p.transferStep(op.Result, false, true)
			if !ok || inferredEntry && len(step.normal) == 0 {
				return false
			}
			for _, id := range step.escaping {
				if !inferredEntry && !p.acceptsResult(fn.Result, id) {
					return false
				}
			}
		}
		if op.receiver.Valid() && (!op.Call.Valid() || op.Sizeof != 0 || op.Choice != nil) {
			return false
		}
		if op.InvertsEquality() && op.inverted != op.Call {
			return false
		}
		for j := len(op.Uses) - 1; j >= 0; j-- {
			u := op.Uses[j]
			if u.Name == "" && u.Definition != 0 {
				if len(roots) == 0 || roots[len(roots)-1] != u.Definition || !p.checkedNestedResult(b.Scope, b.Operations[u.Definition-1].Result) {
					return false
				}
				roots = roots[:len(roots)-1]
			}
		}
		end := owner.Start
		if len(roots) != 0 {
			end = b.Operations[roots[len(roots)-1]-1].Origin.End
		}
		roots = append(roots, i+1)
		if op.Name != "" {
			d := op.Definition
			if op.Name == "_" || b.definition(op.Name) != i+1 || namedParameterIndex(fn.Parameters, op.Name) >= 0 || !owner.contains(d) || d.Start < end || d.End <= d.Start || d.End-d.Start != uint32(len(op.Name)) || i+1 == b.Result {
				return false
			}
			end = d.End
		} else if op.Definition != (Span{}) {
			return false
		}
		if !owner.contains(op.Origin) || op.Origin.Start < end || op.Origin.Start >= op.Origin.End {
			return false
		}
		if op.StringLiteral != nil {
			value := op
			value.Name, value.Definition = "", Span{}
			if region || start != 0 || owner != fn.Origin.Primary || op.Name == "" || op.Index != nil || !value.indexValueOnly() || !p.validIndexSource(b.Scope, op) {
				return false
			}
			continue
		}
		if op.Index != nil {
			if region || start != 0 || owner != fn.Origin.Primary || !p.validIndexBinding(fn, b, i) {
				return false
			}
			continue
		}
		if op.Sizeof != 0 {
			if !region || !p.validSizeof(fn, b.Scope, op) {
				return false
			}
			continue
		}
		if op.Choice != nil {
			if region && slots == nil || !p.validChoice(fn, b, i, slots) {
				return false
			}
			continue
		}
		if op.Call == 0 {
			if op.Integer != nil && !b.validFoldReads(*op.Integer, i) {
				return false
			}
			if !reflect.DeepEqual(op.Plan, ResolvedCallPlan{}) {
				return false
			}
			if op.Name != "" && op.Integer == nil {
				if region || len(aliases) == 0 || len(op.Uses) != 1 || op.Effect != EffectPure || !op.Result.Valid() {
					return false
				}
				u := op.Uses[0]
				if aliases[0] != (bodyAlias{op.Name, op.Definition, u}) || u.Origin != op.Origin || u.Name == "" || !b.validBodyReference(fn, i, u, CallArgument{Type: op.Result}) {
					return false
				}
				aliases = aliases[1:]
				continue
			}
			if op.Name != "" {
				if !validBodyInteger(*op.Integer, op.Origin) || len(op.Uses) != 0 || op.Result != 0 || op.Effect != 0 {
					return false
				}
				continue
			}
			if !b.resultOperand(i) || fn.ResultPending && !b.isEntry() || !fn.ResultPending && !p.acceptsResult(fn.Result, op.Result) || op.Effect != EffectPure {
				return false
			}
			if op.emptyRead() {
				u := op.Uses[0]
				if region || i+1 != b.Result || op.Integer != nil || u.Origin != op.Origin || u.Origin.End-u.Origin.Start != uint32(len(u.Name)) || !op.Result.Valid() || p.emptyValue(b.Scope, u.Name) != op.Result || b.definition(u.Name) != 0 || namedParameterIndex(fn.Parameters, u.Name) >= 0 {
					return false
				}
				continue
			}
			if !p.checkedResultRead(fn, b, i, op) {
				return false
			}
			if arg := op.Integer; arg != nil {
				if len(op.Uses) != 0 || !validBodyInteger(*arg, op.Origin) || !arg.LiteralApplicability.Allows(arg.LiteralNegated, StorageI64) {
					return false
				}
			} else {
				if len(op.Uses) != 1 {
					return false
				}
				u := op.Uses[0]
				if u.Origin != op.Origin || u.Name == "" || u.Origin.End-u.Origin.Start != uint32(len(u.Name)) || !b.validBodyReference(fn, i, u, CallArgument{Type: op.Result}) {
					return false
				}
			}
			if fn.ResultPending && p.inferredBodyResult(fn, b, op) != op.Result {
				return false
			}
			continue
		}
		call, ok := p.findCall(op.Call)
		if op.Integer != nil || !ok || call.Scope != b.Scope || call.Origin.Primary != op.Origin || call.Callee != 0 || call.Curry || call.Indirect != nil || call.Indexed != nil || call.DeferredOwner.Valid() || len(call.Arguments) != len(op.Uses) {
			return false
		}
		if b.shadowsCall(&p, fn, i, call) || i+1 == b.Result && fn.Result.Valid() && !p.acceptsResult(fn.Result, op.Result) {
			return false
		}
		prev := op.Origin.Start
		if !call.validReceiverSource() || call.hasReceiver() && (len(op.Uses) == 0 || op.Uses[0].Origin != call.receiverSpan) {
			return false
		}
		if call.CallReceiver != op.receiver.Valid() || call.CallReceiver && op.receiver != call.Arguments[0].FromCall {
			return false
		}
		if call.Receiver != "" {
			use := op.Uses[0]
			if use.Name != call.Receiver {
				return false
			}
			if producer := call.receiverToken.producer; producer.Valid() {
				if b.sourceCall(use, i) != producer {
					return false
				}
			} else if use.Parameter == 0 && !call.stringReceiver() {
				return false
			}
		}
		for j, use := range op.Uses {
			if !op.Origin.contains(use.Origin) || use.Origin.Start < prev || use.Origin.End <= use.Origin.Start || use.Name != "" && use.Origin.End-use.Origin.Start != uint32(len(use.Name)) {
				return false
			}
			prev = use.Origin.End
			arg := call.Arguments[j]
			arg.Name, arg.Ordinal = "", nil // formal labels are checked by the plan
			if use.Definition != 0 || use.Parameter != 0 {
				if !b.validBodyReference(fn, i, use, arg) {
					return false
				}
			} else if s := arg.StringLiteral; s != nil {
				if use.Name != "" || s.Origin.Primary != use.Origin || !arg.Valid() || arg != (CallArgument{Literal: LiteralString, LiteralTemplate: true, StringLiteral: s}) {
					return false
				}
			} else if use.Name != "" || !validBodyInteger(arg, use.Origin) || !b.validFoldReads(arg, i) {
				return false
			}
		}
		// An inversion is evidence about an infix equality, never a general
		// call modifier. Check even definitions with no choice consumer.
		if op.InvertsEquality() {
			if _, valid := p.comparisonTruth(b.Scope, op, b); !valid {
				return false
			}
		}
	}
	return len(aliases) == 0 && (!region || len(roots) == 1)
}

func (b *CheckedBody) validBodyReference(fn Function, before int, use BodyUse, arg CallArgument) bool {
	if use.Definition == 0 {
		return use.Parameter > 0 && namedParameterIndex(fn.Parameters, use.Name)+1 == use.Parameter && arg == (CallArgument{Type: fn.Parameters[use.Parameter-1].Type})
	}
	if use.Parameter != 0 || use.Definition < 1 || use.Definition > before {
		return false
	}
	def := b.Operations[use.Definition-1]
	if def.Name != use.Name {
		return false
	}
	if def.Name == "" {
		return (def.Call.Valid() || def.Choice != nil || def.Sizeof != 0) && def.Result.Valid() && def.Origin == use.Origin && def.Origin != b.Operations[before].Origin &&
			arg == (CallArgument{Type: def.Result, FromCall: def.Call})
	}
	if text := def.StringLiteral; text != nil && b.Operations[before].Index == nil {
		src := arg.localSource
		return src != nil && src.Owner == fn.ID && src.Name == use.Name && src.Use == use.Origin &&
			src.Definition == def.Definition && src.Initializer == def.Origin && src.Text == text.Text &&
			arg == (CallArgument{Literal: LiteralString, LiteralTemplate: true, localSource: src})
	}
	if def.Integer != nil {
		if before+1 == b.Result && b.Operations[before].Call == 0 {
			return def.Integer.LiteralApplicability.Allows(def.Integer.LiteralNegated, StorageI64)
		}
		// A use has its own source token; the defining value does not.
		if source := arg.localSource; source != nil {
			if source.Name != use.Name || source.Use != use.Origin || source.Initializer != def.Origin {
				return false
			}
			arg.localSource = nil
		}
		return reflect.DeepEqual(*def.Integer, arg)
	}
	return def.Result.Valid() && arg == (CallArgument{Type: def.Result})
}

func validBodyInteger(a CallArgument, span Span) bool {
	l := a.IntegerLiteral
	if l == nil || !a.Valid() || !span.contains(l.Origin.Primary) {
		return false
	}
	want := CallArgument{
		IntegerLiteral: l, LiteralTemplate: true, Literal: LiteralInteger,
		LiteralApplicability: l.Applicability(), LiteralNegated: a.LiteralNegated,
		FoldedSource: a.FoldedSource, fold: a.fold,
	}
	if a != want {
		return false
	}
	s := l.Origin.Primary
	if a.FoldedSource != "" {
		return span == s
	}
	return s.End-s.Start == uint32(len(l.Text)) && (!a.LiteralNegated || s.Start > span.Start || l.Sign == IntegerLiteralSignNegative)
}
