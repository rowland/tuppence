package ir

import "slices"

// ApplyInferredErrorTypes adds concrete error types discovered by later
// analysis to an error-capable union. The open member remains so the
// union keeps its open/exhaustiveness semantics.
func (p *IndexedProgram) ApplyInferredErrorTypes(unionID TypeID, inferred []TypeID) bool {
	if p == nil || !unionID.Valid() {
		return false
	}
	index := -1
	for i, typ := range p.Types {
		if typ.ID == unionID {
			index = i
			break
		}
	}
	if index < 0 || !p.Types[index].Valid() || !p.Types.HasOpenError(p.Types[index]) {
		return false
	}
	seen := make(map[TypeID]struct{}, len(p.Types[index].Elements)+len(inferred))
	for _, element := range p.Types[index].Elements {
		seen[element] = struct{}{}
	}
	seenTypes := make(map[TypeID]bool)
	elements := append([]TypeID(nil), p.Types[index].Elements...)
	for _, element := range inferred {
		member, ok := p.findType(element)
		// Inference adds concrete error declarations, never a union (including
		// the destination itself), a synthetic leaf or a success type.
		if !ok || !member.Valid() || !member.IsError || !p.validTypeForGenericOwner(element, 0, seenTypes, false) {
			return false
		}
		if _, ok := seen[element]; !ok {
			seen[element] = struct{}{}
			elements = append(elements, element)
		}
	}
	// Nominal recursion is fine, but an inferred error cannot depend on
	// the very union being extended.
	if seenTypes[unionID] {
		return false
	}
	next := *p
	next.Types = slices.Clone(p.Types)
	next.Types[index].Elements = elements
	if !next.Valid() {
		return false
	}
	p.Types = next.Types
	return true
}
