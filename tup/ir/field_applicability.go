package ir

import (
	"fmt"
	"slices"
)

// checkDirectField handles one named projection on a known tuple. An absent
// result binding does not prevent checking the receiver's shape. When the
// projected type is concrete, the evidence also carries a new result binding.
func (p IndexedProgram) checkDirectField(call CallExpr, function Function) (FieldProjectionEvidence, string, string) {
	if len(function.FieldRequirements) != 1 {
		return FieldProjectionEvidence{}, "", ""
	}
	bindings, ok := p.bindGenericCallArguments(call, function)
	if !ok {
		return FieldProjectionEvidence{}, "", ""
	}
	requirement := function.FieldRequirements[0]
	receiverID, ok := p.directFieldTerm(requirement.Receiver, function, bindings)
	if !ok {
		return FieldProjectionEvidence{}, "", ""
	}
	receiver, ok := p.Types.Find(receiverID)
	if !ok || receiver.Kind != TypeTuple || !receiver.Valid() {
		return FieldProjectionEvidence{}, "", ""
	}
	slot := slices.Index(receiver.ElementNames, requirement.Name)
	if slot < 0 || requirement.Name == "" || requirement.Name == "_" {
		return FieldProjectionEvidence{}, "GENERIC_FIELD_MISSING", fmt.Sprintf("tuple argument is missing required field %q", requirement.Name)
	}
	actual := receiver.Elements[slot]
	if !actual.Valid() {
		return FieldProjectionEvidence{}, "", ""
	}
	expected, ok := p.directFieldTerm(requirement.Result, function, bindings)
	if !ok {
		return FieldProjectionEvidence{}, "", ""
	}
	if expected.Valid() && expected != actual {
		return FieldProjectionEvidence{}, "GENERIC_FIELD_TYPE_MISMATCH", fmt.Sprintf("tuple field %q has a different type than required", requirement.Name)
	}
	evidence := FieldProjectionEvidence{Candidate: function.ID, Receiver: receiver.ID, Slot: uint32(slot), Type: actual}
	if !expected.Valid() && requirement.Result == function.Result && p.concreteProjectionType(actual, make(map[TypeID]bool)) {
		// An unbound directFieldTerm is necessarily a declaration-local binder.
		evidence.ResultBinder = requirement.Result
	}
	return evidence, "", ""
}

// Projection evidence may mention open or opaque types, but those cannot
// supply new concrete type arguments, even when nested in a structural type.
func (p IndexedProgram) concreteProjectionType(id TypeID, seen map[TypeID]bool) bool {
	if seen[id] {
		return true
	}
	typ, ok := p.Types.Find(id)
	if !ok || !typ.Valid() || typ.Kind == TypeAny || typ.Kind == TypeGenericParameter || typ.ErrorPlaceholder {
		return false
	}
	seen[id] = true
	if typ.Element.Valid() && !p.concreteProjectionType(typ.Element, seen) {
		return false
	}
	for _, element := range typ.Elements {
		if !p.concreteProjectionType(element, seen) {
			return false
		}
	}
	return true
}

// A zero ID with ok=true is an unbound local parameter, not an unsupported term.
func (p IndexedProgram) directFieldTerm(id TypeID, function Function, bindings GenericCallBindings) (TypeID, bool) {
	term, ok := p.Types.Find(id)
	if !ok {
		return 0, false
	}
	if term.Kind != TypeGenericParameter {
		return id, p.validTypeForGenericOwner(id, 0, make(map[TypeID]bool), false)
	}
	slot := slices.Index(function.GenericParameters, term.Name)
	if term.Declaration != function.Declaration || slot < 0 {
		return 0, false
	}
	return bindings.TypeArguments[slot], true
}
