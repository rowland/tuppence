package ir

import "slices"

func (t Type) structuredCallResult() bool {
	return t.Kind == TypeTuple || t.Kind == TypeArray || t.Kind == TypeUnion || t.Kind == TypeNilable || t.Kind == TypeCallable
}

// Intern before the next expression can consume this call. A read-only query
// can then replay the substitution without changing the snapshot.
func (p *IndexedProgram) installCallResult(call CallExpr) {
	if p.index != nil && !p.index.hasStructuredResults || !call.completeResultCall() || call.Indirect != nil || call.Constructed.Valid() {
		return
	}
	r := p.FindCallCandidatesWithResolution(call)
	if len(r.Functions) != 1 || r.OverloadAmbiguity != nil {
		return
	}
	fn, ok := p.findFunction(r.Functions[0])
	if !ok || !fn.Generic || fn.ResultPending {
		return
	}
	result, _ := p.findType(fn.Result)
	if !result.structuredCallResult() {
		return
	}
	b := p.bodyTupleBuilder()
	id := p.resolveBoundResult(fn, r, b)
	if b.err != nil {
		p.Diagnostics = append(p.Diagnostics, *b.err)
		return
	}
	if id.Valid() {
		p.publishBodyTuples(*b.extra)
	}
}

// Substitute the selected signature, never a consumer type. Concrete terms
// (including nominal declarations) are leaves. Only open structural nodes
// are rebuilt. A nil allocator means replay against published rows only.
func (p IndexedProgram) resultTerm(fn Function, bound GenericCandidateBindings, id TypeID, b *tupleBuilder, call CallExpr, depth int) TypeID {
	if term, ok := p.concreteSignatureTerm(fn, bound.TypeArguments, bound.ProjectedResult, id); ok || term.ErrorPlaceholder && p.typedCallValue(term.ID) {
		return term.ID
	}
	term, ok := p.findType(id)
	if !ok || depth >= 64 || term.Template != nil || term.ErrorPlaceholder && len(term.Elements) == 0 {
		return 0
	}
	child := func(x TypeID) TypeID { return p.resultTerm(fn, bound, x, b, call, depth+1) }
	list := func(xs []TypeID) []TypeID {
		out := make([]TypeID, len(xs))
		for i, x := range xs {
			out[i] = child(x)
			if !out[i].Valid() {
				return nil
			}
		}
		return out
	}
	if a := term.Application; a != nil {
		args := list(a.Arguments)
		if args == nil {
			return 0
		}
		return b.apply(a.Base, args, call.Origin, 0)
	}
	if !p.anonymousValueMember(term) {
		return 0
	}
	shape := Type{Kind: term.Kind, Origin: call.Origin}
	switch term.Kind {
	case TypeCallable:
		if term.Callable == nil {
			return 0
		}
		sig := *term.Callable
		sig.Parameters = slices.Clone(sig.Parameters)
		for i, arg := range sig.Parameters {
			sig.Parameters[i].Type = child(arg.Type)
			if !sig.Parameters[i].Type.Valid() {
				return 0
			}
		}
		sig.Result = child(sig.Result)
		if !sig.Result.Valid() {
			return 0
		}
		shape.Callable = &sig
	case TypeTuple, TypeUnion:
		// The error alternative is not a binder or a member to discard.
		shape.ErrorPlaceholder = term.ErrorPlaceholder
		shape.Elements = list(term.Elements)
		if shape.Elements == nil {
			return 0
		}
		shape.ElementNames = slices.Clone(term.ElementNames)
	case TypeArray, TypeNilable:
		shape.Element = child(term.Element)
		if !shape.Element.Valid() {
			return 0
		}
		shape.FixedLength, shape.Length = term.FixedLength, term.Length
	default:
		return 0
	}
	matches := func(x Type) bool {
		return x.Kind == shape.Kind && x.ErrorPlaceholder == shape.ErrorPlaceholder && x.Element == shape.Element &&
			(shape.Kind != TypeCallable || sameCallback(x.Callable, shape.Callable)) &&
			x.FixedLength == shape.FixedLength && x.Length == shape.Length &&
			slices.Equal(x.Elements, shape.Elements) && slices.Equal(x.ElementNames, shape.ElementNames) &&
			len(x.ElementDefaults) == 0 && p.anonymousValueMember(x)
	}
	// Preserve the incoming array identity for forwarding calls.
	if depth == 0 && shape.Kind == TypeArray {
		for _, arg := range call.Arguments {
			if t, ok := p.findType(arg.Type); ok && matches(t) {
				return t.ID
			}
		}
	}
	for _, table := range []TypeTable{b.base, *b.extra} {
		for _, x := range table {
			if matches(x) {
				return x.ID
			}
		}
	}
	if b.add == nil {
		return 0
	}
	return b.add(shape)
}
