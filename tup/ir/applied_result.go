package ir

import "slices"

func (t Type) structuredCallResult() bool {
	return t.Kind == TypeTuple || t.Kind == TypeArray || t.Kind == TypeUnion || t.Kind == TypeCallable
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
	if !ok || !fn.Generic || len(r.GenericBindings) != 1 {
		return
	}
	b := p.bodyTupleBuilder()
	for _, param := range fn.Parameters {
		if formal, _ := p.findType(param.Type); formal.Kind == TypeUnion {
			if !p.resultTerm(fn, r.GenericBindings[0], formal.ID, b, call, 0).Valid() {
				return
			}
		}
	}
	result, _ := p.findType(fn.Result)
	if !fn.ResultPending && result.structuredCallResult() && !p.resolveBoundResult(fn, r, b).Valid() && b.err == nil {
		return
	}
	if b.err != nil {
		p.Diagnostics = append(p.Diagnostics, *b.err)
		return
	}
	p.publishBodyTuples(*b.extra)
}

func (p IndexedProgram) boundUnionFormal(fn Function, match genericArgumentMatch, id TypeID, b *tupleBuilder, call CallExpr) TypeID {
	if b == nil {
		b = &tupleBuilder{base: p.Types, extra: new(TypeTable)}
	}
	bound := GenericCandidateBindings{Candidate: fn.ID, GenericCallBindings: match.bindings()}
	return p.resultTerm(fn, bound, id, b, call, 0)
}

// Substitute the selected signature, never a consumer type. Concrete terms
// (including nominal declarations) are leaves. Only open structural nodes
// are rebuilt. A nil allocator means replay against published rows only.
func (p IndexedProgram) resultTerm(fn Function, bound GenericCandidateBindings, id TypeID, b *tupleBuilder, call CallExpr, depth int) TypeID {
	if term, ok := p.concreteSignatureTerm(fn, bound.TypeArguments, bound.ProjectedResult, id); ok {
		return term.ID
	}
	term, ok := p.findType(id)
	if !ok || depth >= 64 || term.Template != nil {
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

		shape.Elements = list(term.Elements)
		if shape.Elements == nil {
			return 0
		}
		if term.Kind == TypeUnion {
			shape.Elements = p.unionMembers(shape.Elements, *b.extra)
		}
		shape.ElementNames = slices.Clone(term.ElementNames)
	case TypeArray:
		shape.Element = child(term.Element)
		if !shape.Element.Valid() {
			return 0
		}
		shape.FixedLength, shape.Length = term.FixedLength, term.Length
	default:
		return 0
	}
	matches := func(x Type) bool {
		return x.Kind == shape.Kind && x.Element == shape.Element &&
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
