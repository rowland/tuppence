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
			if !resultTerm(*p, fn, r.GenericBindings[0], formal.ID, b, call, 0).Valid() {
				return
			}
		}
	}
	result, _ := p.findType(fn.Result)
	if !fn.ResultPending && result.structuredCallResult() && !resolveBoundResult(*p, fn, r, b).Valid() && b.err == nil {
		return
	}
	if b.err != nil {
		p.Diagnostics = append(p.Diagnostics, *b.err)
		return
	}
	p.publishBodyTuples(*b.extra)
}

// resultTypes resolves substituted terms. Frozen queries only see published
// rows; writers may also reuse or stage rows in their own transaction.
type resultTypes interface {
	application(TypeID, []TypeID, Origin) TypeID
	staged() TypeTable
	shape(IndexedProgram, Type) TypeID
}

type frozenResults TypeTable

func (frozenResults) staged() TypeTable   { return nil }
func (b *tupleBuilder) staged() TypeTable { return *b.extra }

func boundUnionFormal[T resultTypes](p IndexedProgram, fn Function, match genericArgumentMatch, id TypeID, b T, call CallExpr) TypeID {
	bound := GenericCandidateBindings{Candidate: fn.ID, GenericCallBindings: match.bindings()}
	return resultTerm(p, fn, bound, id, b, call, 0)
}

// Substitute the selected signature, never a consumer type. Concrete terms
// (including nominal declarations) are leaves. Only open structural nodes
// are rebuilt. Replay and construction traverse exactly the same terms.
func resultTerm[T resultTypes](p IndexedProgram, fn Function, bound GenericCandidateBindings, id TypeID, b T, call CallExpr, depth int) TypeID {
	if term, ok := p.concreteSignatureTerm(fn, bound.TypeArguments, bound.ProjectedResult, id); ok {
		return term.ID
	}
	term, ok := p.findType(id)
	if !ok || depth >= 64 || term.Template != nil {
		return 0
	}
	child := func(x TypeID) TypeID { return resultTerm(p, fn, bound, x, b, call, depth+1) }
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
		return b.application(a.Base, args, call.Origin)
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
			shape.Elements = p.unionMembers(shape.Elements, b.staged())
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
	// Preserve the incoming array identity for forwarding calls.
	if depth == 0 && shape.Kind == TypeArray {
		for _, arg := range call.Arguments {
			if t, ok := p.findType(arg.Type); ok && p.matchesResultShape(shape, t) {
				return t.ID
			}
		}
	}
	return b.shape(p, shape)
}

func (p IndexedProgram) findResultShape(shape Type, base, staged TypeTable) TypeID {
	for _, table := range []TypeTable{base, staged} {
		for _, x := range table {
			if p.matchesResultShape(shape, x) {
				return x.ID
			}
		}
	}
	return 0
}

func (f frozenResults) shape(p IndexedProgram, shape Type) TypeID {
	return p.findResultShape(shape, TypeTable(f), nil)
}

func (b *tupleBuilder) shape(p IndexedProgram, shape Type) TypeID {
	if id := p.findResultShape(shape, b.base, *b.extra); id.Valid() {
		return id
	}
	return b.add(shape)
}

func (p IndexedProgram) matchesResultShape(shape, x Type) bool {
	return x.Kind == shape.Kind && x.Element == shape.Element &&
		(shape.Kind != TypeCallable || sameCallback(x.Callable, shape.Callable)) &&
		x.FixedLength == shape.FixedLength && x.Length == shape.Length &&
		slices.Equal(x.Elements, shape.Elements) && slices.Equal(x.ElementNames, shape.ElementNames) &&
		len(x.ElementDefaults) == 0 && p.anonymousValueMember(x)
}
