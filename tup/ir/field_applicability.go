package ir

import (
	"fmt"
	"slices"
)

// checkDirectField handles one named projection on a known tuple. An absent
// result binding does not prevent checking the receiver's shape. Successful
// evidence records the projected type without solving a result-only binder.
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
	return FieldProjectionEvidence{Candidate: function.ID, Receiver: receiver.ID, Slot: uint32(slot), Type: actual}, "", ""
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
