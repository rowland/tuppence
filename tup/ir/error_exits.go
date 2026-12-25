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

// Infer complete exits before their consumers, but leave publication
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
		decl := b.declaration
		if decl == nil || decl.Body == nil || decl.Body.Body == nil || decl.Body.Source != decl.Source {
			continue
		}
		block := decl.Body.Body
		tail := block.Expression
		if ret, ok := tail.(*ast.ReturnExpression); ok && ret != nil {
			tail = ret.Expression
		}
		if simpleExitCall(tail) && len(block.Statements) == 0 {
			forwards = append(forwards, b)
			continue
		}
		simple, transfers := exitPrefix(block.Statements)
		if operands, _ := transferOperands(tail); simple && (len(operands) > 0 || transfers && (parsedBareName(tail) != "" || simpleExitCall(tail))) {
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
		target   Type
		marker   int
		exit     terminalExit
		admitted []TypeID
	}
	var ready []edge
	waiting := map[TypeID][]edge{}
	// Selection needs closed arguments; a binding likewise needs a closed
	// initializer before its continuation can be typed. Neither has a
	// selected terminal edge to resume yet.
	arguments := map[TypeID][]parsedCallBody{}
	bind := func(b parsedCallBody) {
		fn := p.Functions[b.index]
		first, before := len(probe.Calls), len(probe.Diagnostics)
		var terminal terminalExit
		var flow initializerFlow
		probe.collectBodyCalls(b, &returns, prefixes, computed, &terminal, &flow)
		if flow.await.Valid() {
			arguments[flow.await] = append(arguments[flow.await], b)
			return
		}
		if len(probe.Diagnostics) != before || !flow.stopped && !terminal.at.Valid() || !probe.bindExitTypes(fn, probe.Calls[first:], &terminal) {
			return
		}
		u, _ := p.findType(fn.Result)
		ready = append(ready, edge{target: u, marker: p.errorMarker(u), exit: terminal, admitted: flow.escaped})
	}
	for _, b := range forwards {
		bind(b)
	}
	// Suspend on the first reachable open operand. Resume at that operand,
	// retaining prior admitted alternatives, never re-running earlier calls.
	for i := 0; i < len(ready); i++ {
		e := ready[i]
		for {
			if e.exit.at.Valid() {
				view := p
				id := e.exit.typ
				if _, ok := p.findType(id); !ok {
					view = &probe
				}
				src, _ := view.findType(id)
				if view.errorMarker(src) >= 0 {
					waiting[id] = append(waiting[id], e)
					break
				}
				values, more, d := view.checkExitOperand(e.target.ID, e.exit, nil)
				if d != nil || !more && len(values) == 0 {
					break
				}
				if view == &probe {
					values = view.valueMembers(values)
				}
				e.admitted = append(e.admitted, values...)
				if more {
					e.exit = e.exit.next()
					continue
				}
			}
			result := p.closedErrorResult(e.target, e.marker, e.admitted...)
			if !result.Valid() || slices.ContainsFunc(result.Elements, func(id TypeID) bool { _, ok := p.findType(id); return !ok }) {
				break
			}
			publish(result)
			// Reborrow the sealed prefix after copy-on-write. If the probe
			// appended private products, its clipped table is already detached.
			if len(probe.Types) == len(p.Types) {
				probe.Types = slices.Clip(p.Types)
			} else {
				probe.Types[p.index.types[result.ID]] = result
			}
			for _, b := range arguments[result.ID] {
				bind(b)
			}
			delete(arguments, result.ID)
			ready = append(ready, waiting[result.ID]...)
			delete(waiting, result.ID)
			break
		}
	}
}

// Discard private call IDs before scheduling. Reads already carry the
// definition-site type. Match call operands to their own selected site.
func (p IndexedProgram) bindExitTypes(fn Function, calls []CallExpr, exit *terminalExit) bool {
	rest := exit.rest
	for _, call := range calls {
		if call.Indirect != nil || !call.completeResultCall() {
			return false
		}
		r := p.FindCallCandidatesWithResolution(call)
		if len(r.Functions) != 1 {
			return false
		}
		target, _ := p.findFunction(r.Functions[0])
		if bodyEffectError(fn.Effect, target.Effect, call.Origin.Primary) != nil {
			return false
		}
		actual, _ := p.selectedCallResult(call, r, true)
		if !actual.Valid() {
			return false
		}
		if exit.call == call.ID {
			exit.returnValue = returnValue{at: exit.at, typ: actual}
			continue
		}
		for len(rest) > 0 && !rest[0].call.Valid() {
			rest = rest[1:]
		}
		if len(rest) > 0 && rest[0].call == call.ID {
			rest[0] = returnValue{at: rest[0].at, typ: actual}
			rest = rest[1:]
		}
	}

	return !exit.call.Valid() && !slices.ContainsFunc(rest, func(v returnValue) bool { return v.call.Valid() })
}
