package ir

// ApplyInferredErrorTypes adds concrete error types discovered by later
// analysis to an error-capable union. The placeholder remains set so the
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
	if index < 0 || p.Types[index].Kind != TypeUnion || !p.Types[index].ErrorPlaceholder {
		return false
	}
	seen := make(map[TypeID]struct{}, len(p.Types[index].Elements)+len(inferred))
	for _, element := range p.Types[index].Elements {
		seen[element] = struct{}{}
	}
	seenTypes := make(map[TypeID]bool)
	for _, element := range inferred {
		if !element.Valid() || !p.validTypeForGenericOwner(element, 0, seenTypes, false) {
			return false
		}
		if _, ok := seen[element]; !ok {
			seen[element] = struct{}{}
		}
	}
	elements := append([]TypeID(nil), p.Types[index].Elements...)
	for _, element := range inferred {
		if len(elements) == 0 || elements[len(elements)-1] != element {
			alreadyPresent := false
			for _, existing := range elements {
				if existing == element {
					alreadyPresent = true
					break
				}
			}
			if !alreadyPresent {
				elements = append(elements, element)
			}
		}
	}
	p.Types[index].Elements = elements
	return true
}
