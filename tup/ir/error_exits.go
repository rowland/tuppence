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

func (p IndexedProgram) publishableResult(result Type) bool {
	return result.Valid() && !slices.ContainsFunc(result.Elements, func(id TypeID) bool { _, ok := p.findType(id); return !ok })
}

// Infer complete exits before their consumers, but leave publication
// of calls, diagnostics and specializations to the source-order body pass.
func (p *IndexedProgram) resolveErrorExits(bodies []parsedCallBody) map[TypeID][]Diagnostic {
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
		tail := exitExpression(block.Expression)
		syntax := transferSyntax{p, b.callScope}
		_, _, forward := syntax.planTransfers(block.Statements, tail)
		if !forward {
			_, forward = syntax.sequentialExit(block.Statements, tail)
		}
		if forward || syntax.branchExits(block.Statements, tail) != nil {
			forwards = append(forwards, b)
		}
	}
	if len(forwards) == 0 {
		return nil
	}
	// One private lowering phase for all edges. Its products can participate
	// in selection and coverage, but their IDs cannot escape into signatures.
	probe := p.guardProbe()
	var returns []pendingArrayReturn
	prefixes := make(map[*ast.FunctionDeclaration]templatePrefix)
	computed := make(map[ExprID]bool)
	var ready []resultEdge
	waiting := map[TypeID][]resultEdge{}
	// Selection needs closed arguments; a binding likewise needs a closed
	// initializer before its continuation can be typed. Neither has a
	// selected terminal edge to resume yet.
	arguments := map[TypeID][]parsedCallBody{}
	bind := func(b parsedCallBody) {
		fn := p.Functions[b.index]
		first, before := len(probe.Calls), len(probe.Diagnostics)
		var exits []terminalExit
		var flow initializerFlow
		probe.collectBodyCalls(b, &returns, prefixes, computed, &exits, &flow)
		if flow.await.Valid() {
			arguments[flow.await] = append(arguments[flow.await], b)
			return
		}
		if len(probe.Diagnostics) != before || !flow.stopped && len(exits) == 0 || !probe.bindExitTypes(fn, probe.Calls[first:], exits) {
			return
		}
		u, _ := p.findType(fn.Result)
		ready = append(ready, resultEdge{target: u, marker: p.errorMarker(u), exits: exits, admitted: flow.escaped})
	}
	for _, b := range forwards {
		bind(b)
	}
	seal := func(results []Type) {
		for _, result := range results {
			publish(result)
			// Reborrow the sealed prefix after copy-on-write. If the probe
			// appended private products, its clipped table is already detached.
			if len(probe.Types) == len(p.Types) {
				probe.Types = slices.Clip(p.Types)
			} else {
				probe.Types[p.index.types[result.ID]] = result
			}
		}
		// Resume consumers only after every signature in the component is closed.
		for _, result := range results {
			for _, b := range arguments[result.ID] {
				bind(b)
			}
			delete(arguments, result.ID)
			for _, pending := range waiting[result.ID] {
				if t, _ := p.findType(pending.target.ID); p.errorMarker(t) >= 0 {
					ready = append(ready, pending)
				}
			}
			delete(waiting, result.ID)
		}
	}
	cursor := 0
	for {
		// Suspend on the first reachable open operand. Resume at that operand,
		// retaining prior admitted alternatives, never re-running earlier calls.
		for cursor < len(ready) {
			e := ready[cursor]
			cursor++
			for {
				if len(e.exits) > 0 {
					exit := e.exits[0]
					view := p
					id := exit.typ
					if _, ok := p.findType(id); !ok {
						view = &probe
					}
					src, _ := view.findType(id)
					if view.errorMarker(src) >= 0 {
						waiting[id] = append(waiting[id], e)
						break
					}
					values, more, d := view.checkExitOperand(e.target.ID, exit, nil)
					if d != nil || !more && len(values) == 0 {
						break
					}
					if view == &probe {
						values = view.valueMembers(values)
					}
					e.admitted = append(e.admitted, values...)
					if more {
						e.exits[0] = exit.next()
						continue
					}
					e.exits = e.exits[1:]
					continue
				}
				result := p.closedErrorResult(e.target, e.marker, e.admitted...)
				if !p.publishableResult(result) {
					break
				}
				seal([]Type{result})
				break
			}
		}
		links := make(map[TypeID]resultEdge)
		for _, edges := range waiting {
			for _, e := range edges {
				links[e.target.ID] = e
			}
		}
		results, reports := probe.resultCycles(*p, forwards, links)
		if len(results) == 0 {
			return reports
		}
		seal(results)
	}
}

// Discard private call IDs before scheduling. Reads already carry the
// definition-site type. Match call operands to their own selected site.
func (p IndexedProgram) bindExitTypes(fn Function, calls []CallExpr, exits []terminalExit) bool {
	// Only reachable operands need types, but every written call must be valid.
	operands := make(map[ExprID]*returnValue)
	for i := range exits {
		e := &exits[i]
		if !e.at.Valid() {
			return false
		}
		if e.call.Valid() {
			operands[e.call] = &e.returnValue
		}
		for j := range e.rest {
			if v := &e.rest[j]; v.call.Valid() {
				operands[v.call] = v
			}
		}
	}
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
		if v := operands[call.ID]; v != nil {
			*v = returnValue{at: v.at, typ: actual}
			delete(operands, call.ID)
		}
	}
	return len(operands) == 0
}
