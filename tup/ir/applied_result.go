package ir

// Intern before the next expression can consume this call. A read-only query
// can then replay the substitution without changing the snapshot.
func (p *IndexedProgram) installCallResult(call CallExpr) {
	if p.index != nil && !p.index.hasAppliedResults || !call.completeResultCall() || call.Indirect != nil || call.Constructed.Valid() {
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
	if result.Application == nil {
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

func (p IndexedProgram) resultTerm(fn Function, bound GenericCandidateBindings, id TypeID, b *tupleBuilder, origin Origin, depth int) TypeID {
	if term, ok := p.concreteSignatureTerm(fn, bound.TypeArguments, bound.ProjectedResult, id); ok {
		return term.ID
	}
	term, ok := p.findType(id)
	if !ok || term.Application == nil || depth >= 64 {
		return 0
	}
	a := term.Application
	args := make([]TypeID, len(a.Arguments))
	for i, arg := range a.Arguments {
		args[i] = p.resultTerm(fn, bound, arg, b, origin, depth+1)
		if !args[i].Valid() {
			return 0
		}
	}
	if b == nil {
		b = &tupleBuilder{base: p.Types, extra: new(TypeTable)}
	}
	return b.apply(a.Base, args, origin, 0)
}
