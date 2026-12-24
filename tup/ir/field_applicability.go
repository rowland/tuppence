package ir

import (
	"fmt"
	"slices"
)

// Walk the ordered requirements with candidate-local values for anonymous
// terms. An unresolved hop leaves its dependent receiver unbound.
func (p IndexedProgram) checkFieldRequirements(function Function, bindings genericArgumentMatch, callOrigin Origin) ([]FieldProjectionEvidence, TypeID, *GenericRequirementFailure) {
	var evidence []FieldProjectionEvidence
	var projected map[TypeID]TypeID
	for _, requirement := range function.FieldRequirements {
		projection, code, message := p.checkDirectField(function, requirement, bindings, projected)
		if code != "" {
			return nil, 0, &GenericRequirementFailure{Candidate: function.ID, RequiredAt: requirement.Origin,
				Diagnostic: Diagnostic{Severity: SeverityError, Code: code, Message: message, Origin: callOrigin}}
		}
		if !projection.Candidate.Valid() {
			continue
		}
		if term, ok := p.Types.Find(requirement.Result); ok && term.Kind == TypeProjectionTerm {
			if projected == nil {
				projected = make(map[TypeID]TypeID)
			}
			projected[term.ID] = projection.Type
		}
		if projection.ResultBinder.Valid() {
			binder, _ := p.Types.Find(projection.ResultBinder)
			slot := slices.Index(function.GenericParameters, binder.Name)
			bindings.TypeArguments[slot] = projection.Type
		}
		evidence = append(evidence, projection)
	}
	result := projected[function.Result]
	if result.Valid() && !p.concreteProjectionType(result, make(map[TypeID]bool)) {
		result = 0
	}
	return evidence, result, nil
}

// checkDirectField handles one named projection on a known tuple. An absent
// result binding does not prevent checking the receiver's shape. When the
// projected type is concrete, the evidence also carries a new result binding.
func (p IndexedProgram) checkDirectField(function Function, requirement FieldProjectionRequirement, bindings genericArgumentMatch, projected map[TypeID]TypeID) (FieldProjectionEvidence, string, string) {
	receiverID, ok := p.directFieldTerm(requirement.Receiver, function, bindings, projected)
	if !ok {
		return FieldProjectionEvidence{}, "", ""
	}
	receiver, ok := p.Types.Find(receiverID)
	if ok && receiver.Kind == TypeAny && receiver.Valid() {
		return FieldProjectionEvidence{}, "GENERIC_FIELD_MISSING", fmt.Sprintf("any does not guarantee required field %q", requirement.Name)
	}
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
	expected, ok := p.directFieldTerm(requirement.Result, function, bindings, projected)
	if !ok {
		return FieldProjectionEvidence{}, "", ""
	}
	if expected.Valid() && !p.exactValueType(expected, actual) {
		return FieldProjectionEvidence{}, "GENERIC_FIELD_TYPE_MISMATCH", fmt.Sprintf("tuple field %q has a different type than required", requirement.Name)
	}
	evidence := FieldProjectionEvidence{Candidate: function.ID, Receiver: receiver.ID, Slot: uint32(slot), Type: actual}
	resultTerm, _ := p.Types.Find(requirement.Result)
	if !expected.Valid() && requirement.Result == function.Result && resultTerm.Kind == TypeGenericParameter && p.concreteProjectionType(actual, make(map[TypeID]bool)) {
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
	typ, ok := p.findType(id)
	if !ok || !typ.Valid() || typ.Kind == TypeGenericParameter || typ.Kind == TypeProjectionTerm {
		return false
	}
	seen[id] = true
	if typ.Kind == TypeCallable {
		if !p.concreteProjectionType(typ.Callable.Result, seen) {
			return false
		}
		for _, arg := range typ.Callable.Parameters {
			if !p.concreteProjectionType(arg.Type, seen) {
				return false
			}
		}
	}
	// A template need not store every argument in an expanded field.
	if a := typ.Application; a != nil {
		for _, arg := range a.Arguments {
			if !p.concreteProjectionType(arg, seen) {
				return false
			}
		}
	}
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

// A zero ID with ok=true is an unbound local term, not an unsupported term.
func (p IndexedProgram) directFieldTerm(id TypeID, function Function, bindings genericArgumentMatch, projected map[TypeID]TypeID) (TypeID, bool) {
	term, ok := p.Types.Find(id)
	if !ok {
		return 0, false
	}
	if term.Kind == TypeProjectionTerm {
		return projected[id], term.Declaration == function.Declaration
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
