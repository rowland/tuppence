package ir

import (
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

func isRestFormal(node ast.FunctionTypeParameter) bool {
	switch node.(type) {
	case *ast.RestParameter, *ast.LabeledRestParameter:
		return true
	}
	return false
}

func (f Function) hasRest() bool {
	return restSlot(f.Parameters) >= 0
}

func restSlot(parameters []FunctionParameter) int {
	return slices.IndexFunc(parameters, func(p FunctionParameter) bool { return p.Rest })
}

func validRestTail(parameters []FunctionParameter, types, pending TypeTable) bool {
	i := restSlot(parameters)
	if i < 0 || i == len(parameters)-1 {
		return true
	}
	if i != len(parameters)-2 {
		return false
	}
	last := parameters[i+1]
	typ, ok := types.Find(last.Type)
	if !ok {
		typ, ok = pending.Find(last.Type)
	}
	return ok && !last.Rest && last.Default == 0 && typ.Callable != nil
}

// A rest slot is never an exact arity merely because it received one item.
// Keep tiers independent: a fixed generic must not eliminate a concrete pack.
func (p IndexedProgram) preferFixed(call CallExpr, ids []FunctionID) []FunctionID {
	if call.Curry || len(ids) < 2 {
		return ids
	}
	var fixed [3]bool
	tier := func(f Function) int {
		if f.Generic {
			return 1
		}
		if f.Any {
			return 2
		}
		return 0
	}
	for _, id := range ids {
		f, _ := p.Functions.Find(id)
		if !f.hasRest() {
			fixed[tier(f)] = true
		}
	}
	return slices.DeleteFunc(ids, func(id FunctionID) bool { f, _ := p.Functions.Find(id); return f.hasRest() && fixed[tier(f)] })
}

func (p IndexedProgram) visibleRest(call CallExpr) bool {
	for _, f := range p.Functions {
		if !f.hasRest() {
			continue
		}
		d, ok := p.Declarations.Find(f.Declaration)
		if ok {
			if _, visible := p.callVisibilityDistance(call, d); visible {
				return true
			}
		}
	}
	return false
}

func (p FunctionParameter) bindingType() TypeID {
	if p.Rest {
		return p.RestArray
	}
	return p.Type
}

// Probe every visible peer before ranking. Integer calls need the same
// on-demand storage constructors as rest calls, even without a rest peer.
func (p *IndexedProgram) prepareCallLiterals(call CallExpr) {
	arg, canDefault := call.integerDefaultArgument()
	// Storage applicability still matters for a unary literal outside the
	// integer default range, even though Int cannot resolve a tie there.
	integer := canDefault || (!call.Curry && len(call.Arguments) == 1 && call.Arguments[0].Literal == LiteralInteger)
	if len(call.LocalTemplates) == 0 && !integer && (!slices.ContainsFunc(call.Arguments, func(a CallArgument) bool { return a.Literal.Valid() }) || !p.visibleRest(call)) {
		return
	}
	trial := p.constructorProbe()
	scan := p.callScan(call)
	for _, fn := range p.Functions {
		d, ok := p.Declarations.Find(fn.Declaration)
		if !ok || !scan.possible(d) || fn.Generic || !callMatchesOverloadSelectorPrefix(call, fn) {
			continue
		}
		if _, visible := p.callVisibilityForOwner(call, d, scan.owner); !visible {
			continue
		}
		trial.provideCallLiterals(call, fn.Parameters)
	}
	// Retain competing integer and local template constructors. Dropping
	// them can hide ambiguity or make an already materialized peer win.
	matches := trial.selectCandidateTier(trial.FindCallCandidates(call))
	// The lexical default can be distinct from every formal. Make its
	// constructor available before testing existing casts in the resolver.
	if canDefault && len(matches) > 1 {
		if target, ok := trial.defaultLiteralType(call.Scope, arg); ok {
			trial.ensureStorageConstructor(target)
		}
	}
	if len(matches) == 1 || (len(matches) > 1 && (integer || len(call.LocalTemplates) > 0)) {
		*p = trial
	}
}
