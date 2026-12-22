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

// Keep incomplete argument matching separate from unbound type parameters:
// requirement evidence can fill a type slot without resolving a literal, etc.
type genericArgumentMatch struct {
	TypeArguments     []TypeID
	ArgumentsDeferred bool
}

func (m genericArgumentMatch) bindings() GenericCallBindings {
	return GenericCallBindings{TypeArguments: m.TypeArguments, Deferred: m.ArgumentsDeferred || slices.Contains(m.TypeArguments, 0)}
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
	match, ok := p.matchGenericCallArguments(call, function)
	return match.bindings(), ok
}

func (p IndexedProgram) matchGenericCallArguments(call CallExpr, function Function) (genericArgumentMatch, bool) {
	// Rest selectors identify formal slots, never generic type arguments.
	if call.SelectorRest != 0 {
		return genericArgumentMatch{}, false
	}
	bindings := genericArgumentMatch{
		TypeArguments:     make([]TypeID, len(function.GenericParameters)),
		ArgumentsDeferred: call.Curry && len(call.Arguments) < len(function.Parameters),
	}
	if len(call.SelectorTypes) != 0 {
		if len(call.SelectorTypes) != len(function.GenericParameters) {
			return genericArgumentMatch{}, false
		}
		copy(bindings.TypeArguments, call.SelectorTypes)
	}
	type unionSlot struct{ actual, formal TypeID }
	var unions []unionSlot
	if !matchCallArguments(call, function.Parameters, func(argument CallArgument, parameter FunctionParameter) bool {
		if !argument.Valid() {
			return false
		}
		formal, ok := p.Types.Find(parameter.Type)
		if !ok {
			bindings.ArgumentsDeferred = true
			return true
		}
		if formal.Kind == TypeAny {
			return true
		}
		// A missing actual record is still usable as an opaque TypeID; a
		// known any record cannot supply a concrete type.
		actual, _ := p.Types.Find(argument.Type)
		hasConcreteActual := argument.Type.Valid() && actual.Kind != TypeAny
		if elem, pattern := p.Types.arrayBinder(formal, function); pattern {
			if argument.Literal.Valid() {
				return false
			}
			if !hasConcreteActual {
				bindings.ArgumentsDeferred = true
				return true
			}
			if actual.Kind != TypeArray || formal.FixedLength != actual.FixedLength || formal.Length != actual.Length {
				return false
			}
			value, found := p.Types.Find(actual.Element)
			return found && value.Kind != TypeAny && p.bindTuplePattern(elem, value, function, &bindings)
		}
		if formal.Application != nil && hasConcreteActual {
			return p.bindTuplePattern(formal, actual, function, &bindings)
		}
		if formal.Kind == TypeGenericParameter {
			slot := slices.Index(function.GenericParameters, formal.Name)
			if formal.Declaration != function.Declaration || slot < 0 {
				return false
			}
			if !hasConcreteActual {
				bindings.ArgumentsDeferred = true
				return true
			}
			return p.bindArgumentType(&bindings, slot, argument.Type)
		}
		if formal.Kind == TypeUnion && hasConcreteActual && !p.concreteProjectionType(formal.ID, make(map[TypeID]bool)) {
			unions = append(unions, unionSlot{argument.Type, formal.ID})
			return true
		}
		if !hasConcreteActual || !p.validTypeForGenericOwner(parameter.Type, 0, make(map[TypeID]bool), true) {
			bindings.ArgumentsDeferred = true
			return true
		}
		return p.exactValueType(argument.Type, parameter.Type) || p.fitsUnion(argument.Type, parameter.Type)
	}) {
		return genericArgumentMatch{}, false
	}
	// A union never establishes a binder. Check after all direct arguments,
	// including later named arguments, with a candidate-private type suffix.
	if len(unions) > 0 {
		b := p.bodyTupleBuilder()
		for _, slot := range unions {
			id := p.boundUnionFormal(function, bindings, slot.formal, b, call)
			trial := p
			trial.Types = append(slices.Clip(p.Types), (*b.extra)...)
			if !id.Valid() || !trial.fitsUnion(slot.actual, id) {
				return genericArgumentMatch{}, false
			}
		}
	}
	return bindings, true
}

// Type arguments can be anonymous arrays interned in different modules.
// Unlike call adaptation, matching them requires identity, not just shape.
func (p IndexedProgram) sameGenericTypeArgument(a, b TypeID) bool {
	if p.exactValueType(a, b) {
		return true
	}
	x, ok := p.findType(a)
	if !ok || x.Kind != TypeArray {
		return false
	}
	seen := make(map[TypeID]bool)
	if !p.concreteProjectionType(a, seen) || !p.concreteProjectionType(b, seen) {
		return false
	}
	equal, known := p.compareValueTypes(a, b, make(map[[2]TypeID]bool))
	return known && equal
}

// Preserve the original binding (including an explicit selector), even
// when a later occurrence has an equivalent module-local ID.
func (p IndexedProgram) bindArgumentType(m *genericArgumentMatch, slot int, id TypeID) bool {
	if previous := m.TypeArguments[slot]; previous.Valid() {
		return p.sameGenericTypeArgument(previous, id)
	}
	m.TypeArguments[slot] = id
	return true
}

// Match applications by their nominal heads and ordered arguments, never by
// their expanded fields. This also terminates for recursive tuple definitions.
func (p IndexedProgram) bindTuplePattern(formal, actual Type, fn Function, m *genericArgumentMatch) bool {
	if formal.Kind == TypeGenericParameter {
		i := slices.Index(fn.GenericParameters, formal.Name)
		if i < 0 || formal.Declaration != fn.Declaration {
			return false
		}
		return p.bindArgumentType(m, i, actual.ID)
	}
	a, b := formal.Application, actual.Application
	if a == nil {
		return p.sameGenericTypeArgument(formal.ID, actual.ID)
	}
	if b == nil || a.Base != b.Base || len(a.Arguments) != len(b.Arguments) {
		return false
	}
	for i, id := range a.Arguments {
		v, ok := p.Types.Find(id)
		w, found := p.Types.Find(b.Arguments[i])
		if !ok || !found || !p.bindTuplePattern(v, w, fn, m) {
			return false
		}
	}
	return true
}
