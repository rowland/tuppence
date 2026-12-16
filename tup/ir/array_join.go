package ir

func (f Function) arrayTailType() TypeID {
	if f.ArrayTail.Valid() {
		return f.ArrayTail
	}
	return f.Result
}

// Exit types are alternatives of the result, not alternatives of an element.
// Keep first occurrence order for the dump. Signature-local array IDs can
// differ even when their element identity, fixed flag and length agree.
func (p IndexedProgram) arrayExitTypes(fn Function) []TypeID {
	var members []TypeID
	include := func(id TypeID) {
		for _, prev := range members {
			if p.sameArrayShape(prev, id) {
				return
			}
		}
		members = append(members, id)
	}
	for _, guard := range fn.ArrayGuards {
		include(guard.Type)
	}
	include(fn.arrayTailType())
	return members
}

func (p *IndexedProgram) joinArrayGuards(index int, name string) {
	fn := &p.Functions[index]
	if len(fn.ArrayGuards) == 0 || fn.ResultPending {
		return
	}
	if name != "" && fn.ReturnedArray == 0 && fn.BodyArray == nil && fn.ArrayReturn == nil {
		if i := namedParameterIndex(fn.Parameters, name); i >= 0 && fn.Parameters[i].Type == fn.arrayTailType() {
			fn.ArrayTailParameter = name
		}
	}
	if fn.ArrayTail.Valid() {
		return
	}
	members := p.arrayExitTypes(*fn)
	if len(members) < 2 {
		return
	}
	fn.ArrayTail = fn.Result
	for _, t := range p.Types {
		if p.matchesArrayJoin(t, members) {
			fn.Result = t.ID
			return
		}
	}
	fn.Result = p.callBodyAllocator()(Type{Kind: TypeUnion, Elements: members, Origin: fn.Origin})
}

func (p IndexedProgram) validArrayJoin(fn Function) bool {
	if fn.ArrayTailParameter != "" {
		i := namedParameterIndex(fn.Parameters, fn.ArrayTailParameter)
		if i < 0 || fn.Parameters[i].Type != fn.arrayTailType() || fn.BodyArray != nil || fn.ReturnedArray != 0 || fn.ArrayReturn != nil || fn.BodyReference.Valid() || fn.BodyCall.Valid() || fn.BodyTuple != nil || fn.BodyConstructor.Valid() {
			return false
		}
	}
	if fn.DeclaredArrayUnion {
		if !p.isArrayUnion(fn.Result) || fn.ResultPending || fn.Generic || !overloadSelectorsMatchCanonical(fn) {
			return false
		}
		for _, g := range fn.ArrayGuards {
			if !p.acceptsArrayExit(fn, g.Type) {
				return false
			}
		}
		hasTail := fn.ArrayTailParameter != "" || fn.ArrayReturn != nil || fn.ReturnedArray != 0 || fn.BodyArray != nil
		return hasTail == fn.ArrayTail.Valid() && (!hasTail || p.acceptsArrayExit(fn, fn.ArrayTail))
	}
	if len(fn.ArrayGuards) == 0 {
		return !fn.ArrayTail.Valid() && fn.ArrayTailParameter == ""
	}
	members := p.arrayExitTypes(fn)
	if len(members) == 1 {
		return !fn.ArrayTail.Valid() && p.sameArrayShape(fn.Result, members[0])
	}
	if fn.ArrayTailParameter == "" && fn.ArrayReturn == nil && fn.ReturnedArray == 0 && fn.BodyArray == nil {
		return false
	}
	result, ok := p.Types.Find(fn.Result)
	return ok && fn.ArrayTail.Valid() && p.matchesArrayJoin(result, members)
}

func (p IndexedProgram) matchesArrayJoin(result Type, members []TypeID) bool {
	if result.Kind != TypeUnion || result.ErrorPlaceholder || len(result.Elements) != len(members) {
		return false
	}
	// Compare sets rather than using union declaration order as a priority.
	for _, id := range members {
		found := false
		for _, alt := range result.Elements {
			if p.sameArrayShape(id, alt) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func (p IndexedProgram) isArrayUnion(id TypeID) bool {
	t, ok := p.Types.Find(id)
	if !ok || t.Kind != TypeUnion || t.ErrorPlaceholder || len(t.Elements) < 2 {
		return false
	}
	for _, member := range t.Elements {
		if a, ok := p.Types.Find(member); !ok || a.Kind != TypeArray {
			return false
		}
	}
	return true
}
