package ir

import "slices"

// GenericCallBindings holds provisional substitutions for a single candidate.
// TypeArguments is in the function's generic declaration order; zero means
// unbound. Deferred indicates that signature matching still has work to do.
// Neither field implies that the candidate's contracts have been checked.
type GenericCallBindings struct {
	TypeArguments []TypeID
	Deferred      bool
}

// BindGenericCallArguments matches arguments against the given generic
// candidate's signature, independently of lookup and ranking. It binds direct
// type parameters from concrete argument types and detects contradictory bindings.
// Open any arguments, missing formal types, literals, generic structural patterns,
// and omitted curry arguments can defer matching; this query does not default
// literals or specialize functions.
func (p IndexedProgram) BindGenericCallArguments(call CallExpr, id FunctionID) (GenericCallBindings, bool) {
	function, ok := p.Functions.Find(id)
	if !ok || !function.Generic || len(function.GenericParameters) == 0 || !call.Valid() || !p.callArgumentsHaveNoGenericTypes(call.Arguments) {
		return GenericCallBindings{}, false
	}
	return p.bindGenericCallArguments(call, function)
}

func (p IndexedProgram) bindGenericCallArguments(call CallExpr, function Function) (GenericCallBindings, bool) {
	bindings := GenericCallBindings{
		TypeArguments: make([]TypeID, len(function.GenericParameters)),
		Deferred:      len(call.Arguments) < len(function.Parameters),
	}
	if !matchCallArguments(call, function.Parameters, func(argument CallArgument, parameter FunctionParameter) bool {
		if !argument.Valid() {
			return false
		}
		formal, ok := p.Types.Find(parameter.Type)
		if !ok {
			bindings.Deferred = true
			return true
		}
		if formal.Kind == TypeAny {
			return true
		}
		// A missing actual record is still usable as an opaque TypeID; a
		// known any record cannot supply a concrete type.
		actual, _ := p.Types.Find(argument.Type)
		hasConcreteActual := argument.Type.Valid() && actual.Kind != TypeAny
		if formal.Kind == TypeGenericParameter {
			slot := slices.Index(function.GenericParameters, formal.Name)
			if formal.Declaration != function.Declaration || slot < 0 {
				return false
			}
			if !hasConcreteActual {
				bindings.Deferred = true
				return true
			}
			previous := bindings.TypeArguments[slot]
			if previous.Valid() && previous != argument.Type {
				return false
			}
			bindings.TypeArguments[slot] = argument.Type
			return true
		}
		if !hasConcreteActual || !p.validTypeForGenericOwner(parameter.Type, 0, make(map[TypeID]bool), true) {
			bindings.Deferred = true
			return true
		}
		return argument.Type == parameter.Type
	}) {
		return GenericCallBindings{}, false
	}
	bindings.Deferred = bindings.Deferred || slices.Contains(bindings.TypeArguments, 0)
	return bindings, true
}
