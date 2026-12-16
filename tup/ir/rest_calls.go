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

// Probe the whole family: a fixed peer may need a different literal provider.
// A failed call must not publish speculative constructors.
func (p *IndexedProgram) prepareRestLiterals(call CallExpr) {
	if !slices.ContainsFunc(call.Arguments, func(a CallArgument) bool { return a.Literal.Valid() }) || !p.visibleRest(call) {
		return
	}
	trial := p.constructorProbe()
	for _, fn := range p.Functions {
		d, ok := p.Declarations.Find(fn.Declaration)
		if !ok || fn.Generic || !callMatchesOverloadSelectorPrefix(call, fn) {
			continue
		}
		if _, visible := p.callVisibilityDistance(call, d); !visible {
			continue
		}
		mapCallArgumentSlots(call, fn.Parameters, func(a CallArgument, i int) bool {
			if a.Literal.Valid() {
				trial.ensureStorageConstructor(fn.Parameters[i].Type)
			}
			return true
		})
	}
	if len(trial.FindCallCandidatesWithResolution(call).Functions) == 1 {
		*p = trial
	}
}
