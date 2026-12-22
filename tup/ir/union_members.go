package ir

import "maps"

// HasOpenError reports whether a union includes the inferred error set.
func (types TypeTable) HasOpenError(u Type) bool {
	if u.Kind != TypeUnion {
		return false
	}
	for _, id := range u.Elements {
		if t, ok := types.Find(id); ok && t.Kind == TypeOpenError {
			return true
		}
	}
	return false
}

// FalliblePayload recognizes exactly one success alternative and the open error set.
func (p IndexedProgram) FalliblePayload(u Type) TypeID {
	return p.falliblePayload(u, nil)
}

func (p IndexedProgram) unflattenedUnionMember(parent, member Type) bool {
	return parent.Kind == TypeUnion && member.Kind == TypeUnion && p.anonymousValueMember(parent) && p.anonymousValueMember(member)
}

// The open member and the payload can come from different signature batches.
func (p IndexedProgram) falliblePayload(u Type, pending TypeTable) TypeID {
	if u.Kind != TypeUnion || !u.Valid() || len(u.Elements) != 2 {
		return 0
	}
	var payload TypeID
	for _, id := range u.Elements {
		member, ok := pending.Find(id)
		if !ok {
			member, ok = p.findType(id)
		}
		if !ok || !member.Valid() || member.IsError || id == u.ID || p.unflattenedUnionMember(u, member) {
			return 0
		}
		if member.Kind == TypeOpenError {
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
		if ok && t.Kind == TypeUnion && p.anonymousValueMember(t) {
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
