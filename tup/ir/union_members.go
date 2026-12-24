package ir

import (
	"maps"
	"slices"
)

// HasOpenError reports whether a union includes the inferred error set.
func (types TypeTable) HasOpenError(u Type) bool {
	return (IndexedProgram{Types: types}).errorMarker(u) >= 0
}

// FalliblePayload recognizes a union with exactly one success alternative,
// before or after resolving its error set. Plain success types do not qualify.
func (p IndexedProgram) FalliblePayload(u Type) TypeID {
	return p.falliblePayload(u, nil)
}

func (p IndexedProgram) unflattenedUnionMember(parent, member Type) bool {
	return parent.Kind == TypeUnion && member.Kind == TypeUnion && p.anonymousValueMember(parent) && p.anonymousValueMember(member)
}

// The open member and the payload can come from different signature batches.
func (p IndexedProgram) falliblePayload(u Type, pending TypeTable) TypeID {
	if u.Kind != TypeUnion || !u.Valid() {
		return 0
	}
	var payload TypeID
	for _, id := range u.Elements {
		member, ok := pending.Find(id)
		if !ok {
			member, ok = p.findType(id)
		}
		if !ok || !member.Valid() || id == u.ID || p.unflattenedUnionMember(u, member) {
			return 0
		}
		if member.Kind == TypeOpenError || member.IsError {
			continue
		}
		if payload.Valid() {
			return 0
		}
		payload = id
	}
	return payload
}

// A binder can itself stand for a union. Expand only anonymous unions, keeping
// declaration identity and first occurrence order for diagnostics and replay.
func (p IndexedProgram) unionMembers(ids []TypeID, extra TypeTable) []TypeID {
	return p.expandMembers(ids, extra, p.anonymousValueMember)
}

// Coverage concerns possible values, not the nominal spelling of a union.
// Never replace a written type or generic argument with this projection.
func (p IndexedProgram) valueMembers(ids []TypeID) []TypeID {
	return p.expandMembers(ids, nil, func(Type) bool { return true })
}

func (p IndexedProgram) expandMembers(ids []TypeID, extra TypeTable, expand func(Type) bool) []TypeID {
	seen := make(map[TypeID]bool)
	var out []TypeID
	var add func(TypeID)
	add = func(id TypeID) {
		if seen[id] {
			return
		}
		seen[id] = true
		t, ok := p.findType(id)
		if !ok {
			t, ok = extra.Find(id)
		}
		if ok && t.Kind == TypeUnion && expand(t) {
			for _, m := range t.Elements {
				add(m)
			}
			return
		}
		out = append(out, id)
	}
	for _, id := range ids {
		add(id)
	}
	return out
}

// Membership is semantic, not a comparison of table positions. Unknown
// members cannot establish coverage or prove a mismatch on their own.
func (p IndexedProgram) unionSubset(src, dst []TypeID, seen map[[2]TypeID]bool) (bool, bool) {
	complete := true
	for _, left := range src {
		match, unknown := false, false
		for _, right := range dst {
			// A failed alternative must not leave a visited pair for its sibling.
			same, known := p.compareValueTypes(left, right, maps.Clone(seen))
			if same && known {
				match = true
				break
			}
			unknown = unknown || !known
		}
		if !match && !unknown {
			return false, true
		}
		complete = complete && match
	}
	return complete, complete
}

// Coverage is directional at value boundaries, never at a repeated binder or
// inside a tuple. The original producer keeps its type even when widened.
func (p IndexedProgram) unionCoverage(actual, expected TypeID) (bool, bool) {
	dst, ok := p.findType(expected)
	if !ok || dst.Kind != TypeUnion || !p.typedCallValue(expected) || !p.typedCallValue(actual) {
		return false, false
	}
	return p.coversReturnType(actual, dst)
}

// A checked union can contribute individual leaves (including implicit Nil)
// which are not themselves callable result types.
func (p IndexedProgram) coversReturnType(actual TypeID, dst Type) (bool, bool) {
	// A declared union can itself be a member (Choice in ?Choice).
	// Check its identity before considering coverage of individual variants.
	if slices.Contains(dst.Elements, actual) {
		return true, true
	}
	members := p.valueMembers([]TypeID{actual})
	allowed := p.valueMembers(dst.Elements)
	// An error declaration satisfies the open error alternative, but it
	// is not identical to the open set in a signature or generic binding.
	if p.errorMarker(dst) >= 0 {
		var rest []TypeID
		for _, id := range members {
			if t, ok := p.findType(id); !ok || !t.IsError {
				rest = append(rest, id)
			}
		}
		members = rest
	}
	return p.unionSubset(members, allowed, make(map[[2]TypeID]bool))
}
func (p IndexedProgram) fitsUnion(actual, expected TypeID) bool {
	fits, known := p.unionCoverage(actual, expected)
	return fits && known
}
