package ir

// SwitchRequiresElse reports whether a switch over the type needs an else
// clause for the supplied concrete case type IDs.
func (t Type) SwitchRequiresElse(covered []TypeID) bool {
	if t.Kind != TypeUnion || !t.Valid() {
		return true
	}
	if t.ErrorPlaceholder && len(t.Elements) == 0 {
		return true
	}
	coveredSet := make(map[TypeID]struct{}, len(covered))
	for _, id := range covered {
		coveredSet[id] = struct{}{}
	}
	for _, element := range t.Elements {
		if _, ok := coveredSet[element]; !ok {
			return true
		}
	}
	return false
}
