package ir

import "slices"

// exactValueType compares semantic identities, not call eligibility or
// conversion. Preserve a shared opaque ID; distinct IDs need closed terms
// and the same structural proof here as inside a type application.
func (p IndexedProgram) exactValueType(a, b TypeID) bool {
	if a == b {
		return a.Valid()
	}
	// Reject unrelated heads before walking their component graphs.
	x, ok := p.findType(a)
	if !ok || x.Kind == TypeNominal {
		return false
	}
	if y, found := p.findType(b); !found || x.Kind != y.Kind {
		return false
	}
	seen := make(map[TypeID]bool)
	if !p.concreteProjectionType(a, seen) || !p.concreteProjectionType(b, seen) {
		return false
	}
	equal, known := p.compareValueTypes(a, b, make(map[[2]TypeID]bool))
	return known && equal
}

// A shape-compatible array argument still passes without conversion, even
// when a declared array and an inline array have distinct identities. Never
// use this call rule for repeated binders or structural children.
func (p IndexedProgram) passesUnchanged(actual, formal TypeID) bool {
	return p.exactValueType(actual, formal) || p.sameArrayShape(actual, formal)
}

func (p IndexedProgram) anonymousValueMember(t Type) bool {
	if t.Application != nil || t.Declaration.Valid() {
		return false
	}
	owner, declared := p.typeDeclaration(t)
	return !declared || owner.Name == anonymousTypeOwnerName(t)
}

// Signature interning is module-local. Different anonymous IDs can still
// denote the same ordered tuple, including nested anonymous members.
// Unclassified members cannot prove a mismatch just because IDs differ.
func (p IndexedProgram) compareValueTypes(a, b TypeID, seen map[[2]TypeID]bool) (equal, known bool) {
	if a == b {
		return true, true
	}
	pair := [2]TypeID{a, b}
	if seen[pair] {
		return true, true
	}
	x, ok := p.findType(a)
	y, found := p.findType(b)
	if !ok || !found {
		return false, false
	}
	// An application is identified by its template and ordered arguments,
	// including unused parameters. Never compare its expanded fields.
	if left, right := x.Application, y.Application; left != nil || right != nil {
		if left == nil || right == nil || left.Base != right.Base {
			return false, true
		}
		seen[pair] = true
		return p.compareValueList(left.Arguments, right.Arguments, seen)
	}
	if x.Kind != y.Kind || !p.anonymousValueMember(x) || !p.anonymousValueMember(y) {
		return false, true
	}
	seen[pair] = true
	switch x.Kind {
	case TypeCallable:
		return sameCallback(x.Callable, y.Callable), true
	case TypeUnion:
		xy, k1 := p.unionSubset(x.Elements, y.Elements, seen)
		yx, k2 := p.unionSubset(y.Elements, x.Elements, seen)
		if k1 && !xy || k2 && !yx {
			return false, true
		}
		return xy && yx, k1 && k2
	case TypeArray:
		if x.FixedLength != y.FixedLength || x.Length != y.Length {
			return false, true
		}
		return p.compareValueTypes(x.Element, y.Element, seen)
	case TypeTuple:
		if !slices.Equal(x.ElementNames, y.ElementNames) {
			return false, true
		}
		return p.compareValueList(x.Elements, y.Elements, seen)
	case TypeAny, TypeOpenError, TypeImplicitNil:
		return true, true
	case TypeNominal:
		return false, true
	}
	return false, false
}
func (p IndexedProgram) compareValueList(left, right []TypeID, seen map[[2]TypeID]bool) (equal, known bool) {
	if len(left) != len(right) {
		return false, true
	}
	complete := true
	for i, id := range left {
		same, classified := p.compareValueTypes(id, right[i], seen)
		if classified && !same {
			return false, true
		}
		complete = complete && classified
	}
	return complete, complete
}
