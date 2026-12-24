package ir

import (
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

func (p IndexedProgram) errorMarker(u Type) int {
	if u.Kind != TypeUnion {
		return -1
	}
	return slices.IndexFunc(u.Elements, func(id TypeID) bool { v, _ := p.findType(id); return v.Kind == TypeOpenError })
}

func (p IndexedProgram) directErrorResult(fn Function, decl *ast.FunctionDeclaration) (Type, *Diagnostic) {
	if fn.ResultPending {
		return Type{}, nil
	}
	u, ok := p.findType(fn.Result)
	if !ok || u.Kind != TypeUnion {
		return Type{}, nil
	}
	marker := p.errorMarker(u)
	if marker < 0 {
		return Type{}, nil
	}
	node, _, ok := statementFreeBodyExpression(decl)
	if !ok {
		return Type{}, nil
	}
	expr, ok := node.(ast.Expression)
	if !ok {
		return Type{}, nil
	}
	// A binder explicitly present in the result covers that parameter for
	// every substitution. Do not infer other errors from a symbolic term.
	if fn.Generic {
		i := namedParameterIndex(fn.Parameters, parsedBareName(expr))
		if i < 0 || fn.Parameters[i].Rest {
			return Type{}, nil
		}
		id := fn.Parameters[i].Type
		v, _ := p.findType(id)
		if v.Kind != TypeGenericParameter || !slices.Contains(u.Elements, id) {
			return Type{}, nil
		}
		u.Elements = slices.Delete(slices.Clone(u.Elements), marker, marker+1)
		return u, nil
	}
	reads := bodyReads{p: &p, fn: &fn}
	actual, d := p.checkReturnValue(fn.Result, reads.returnOperand(expr, 0), nil)
	if !actual.Valid() {
		return Type{}, d
	}
	return p.closedErrorResult(u, marker, actual), nil
}

func (p IndexedProgram) closedErrorResult(u Type, marker int, exits ...TypeID) Type {
	// Keep the union even when only one alternative survives.
	members := slices.Delete(slices.Clone(u.Elements), marker, marker+1)
	written := p.valueMembers(members)
	for _, id := range p.valueMembers(exits) {
		v, ok := p.findType(id)
		if !ok || v.Kind == TypeOpenError {
			return Type{}
		}
		if v.IsError && !slices.Contains(written, id) {
			members = append(members, id)
		}
	}
	if len(members) == 0 {
		return Type{}
	}
	u.Elements = members
	return u
}

// Infer complete single exits before their consumers, but leave publication
// of calls, diagnostics and specializations to the source-order body pass.
func (p *IndexedProgram) resolveErrorExits(bodies []parsedCallBody) {
	var forwards []parsedCallBody
	copied := false
	publish := func(u Type) {
		if !copied {
			p.Types = slices.Clone(p.Types)
			copied = true
		}
		p.Types[p.index.types[u.ID]] = u
	}
	for _, b := range bodies {
		fn := p.Functions[b.index]
		u, _ := p.findType(fn.Result)
		if p.errorMarker(u) < 0 {
			continue
		}
		if result, _ := p.directErrorResult(fn, b.declaration); result.Valid() {
			publish(result)
			continue
		}
		if fn.Generic || fn.ResultPending {
			continue
		}
		scope, _ := p.findScope(b.declScope)
		if !scope.Initial {
			continue
		}
		node, _, ok := statementFreeBodyExpression(b.declaration)
		if call, _, _ := exitCall(node); ok && call != nil {
			forwards = append(forwards, b)
		}
	}

	if len(forwards) == 0 {
		return
	}
	// One private lowering phase for all edges. Its products can participate
	// in selection and coverage, but their IDs cannot escape into signatures.
	probe := p.guardProbe()
	var returns []pendingArrayReturn
	prefixes := make(map[*ast.FunctionDeclaration]templatePrefix)
	computed := make(map[ExprID]bool)
	type edge struct {
		target Type
		marker int
		exit   terminalExit
	}
	var ready []edge
	waiting := map[TypeID][]edge{}
	for _, b := range forwards {
		fn := p.Functions[b.index]
		first, before := len(probe.Calls), len(probe.Diagnostics)
		var terminal terminalExit
		probe.collectBodyCalls(b, &returns, prefixes, computed, &terminal)
		if len(probe.Diagnostics) != before || len(probe.Calls) != first+1 || !terminal.call.Valid() {
			continue
		}
		call := probe.Calls[first]
		if call.ID != terminal.call || call.Indirect != nil || !call.completeResultCall() {
			continue
		}
		r := probe.FindCallCandidatesWithResolution(call)
		if len(r.Functions) != 1 {
			continue
		}
		target, _ := probe.findFunction(r.Functions[0])
		if bodyEffectError(fn.Effect, target.Effect, call.Origin.Primary) != nil {
			continue
		}
		actual, _ := probe.selectedCallResult(call, r, true)
		if !actual.Valid() {
			continue
		}
		u, _ := p.findType(fn.Result)
		src, _ := probe.findType(actual)
		terminal.returnValue = returnValue{at: terminal.at, typ: actual}
		e := edge{u, p.errorMarker(u), terminal}
		if probe.errorMarker(src) >= 0 {
			waiting[actual] = append(waiting[actual], e)
		} else {
			ready = append(ready, e)
		}
	}
	for i := 0; i < len(ready); i++ {
		e := ready[i]
		// Read newly closed producers from the builder. Only instantiated
		// results absent from its signature table need the private suffix.
		view := p
		if _, ok := p.findType(e.exit.typ); !ok {
			view = &probe
		}
		exits, _ := view.checkTerminal(e.target.ID, e.exit, nil)
		if len(exits) == 0 {
			continue
		}
		result := view.closedErrorResult(e.target, e.marker, exits...)
		if !result.Valid() || slices.ContainsFunc(result.Elements, func(id TypeID) bool { _, ok := p.findType(id); return !ok }) {
			continue
		}
		publish(result)
		ready = append(ready, waiting[result.ID]...)
		delete(waiting, result.ID)
	}
}
