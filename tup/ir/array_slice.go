package ir

import "slices"

// A slice view preserves the backing owner. This is a directional argument
// adaptation, not type equality or a change to the producer's shape.
func (p IndexedProgram) fixedToSlice(source, target TypeID) bool {
	a, ok := p.Types.Find(source)
	if !ok || a.Kind != TypeArray || !a.FixedLength {
		return false
	}
	b, ok := p.Types.Find(target)
	return ok && b.Kind == TypeArray && !b.FixedLength && a.Element == b.Element
}

func (p IndexedProgram) needsSlice(call CallExpr, fn Function) bool {
	view := false
	mapCallArgumentSlots(call, fn.Parameters, func(arg CallArgument, i int) bool {
		view = view || p.fixedToSlice(arg.Type, fn.Parameters[i].Type)
		return true
	})
	return view
}

// Among otherwise applicable concrete overloads, prefer an exact shape.
// Two candidates needing views remain tied, regardless of source order.
func (p IndexedProgram) preferExactArrays(call CallExpr, ids []FunctionID) []FunctionID {
	if len(ids) < 2 {
		return ids
	}
	var adapted []FunctionID
	exact := false
	for _, id := range ids {
		fn, _ := p.Functions.Find(id)
		if fn.Generic || fn.Any {
			continue
		}
		if p.needsSlice(call, fn) {
			adapted = append(adapted, id)
		} else {
			exact = true
		}
	}
	if !exact || len(adapted) == 0 {
		return ids
	}
	return slices.DeleteFunc(ids, func(id FunctionID) bool { return slices.Contains(adapted, id) })
}

// A bare typed argument with no applicable concrete array formal otherwise
// leaves a recorded, unresolved call with no diagnostic.
func (p IndexedProgram) arrayShapeMismatch(call CallExpr) *Diagnostic {
	for _, fn := range p.Functions {
		if fn.Generic || fn.Any {
			continue
		}
		decl, ok := p.Declarations.Find(fn.Declaration)
		if !ok {
			continue
		}
		if _, ok := p.callVisibilityDistance(call, decl); !ok {
			continue
		}
		mismatch := false
		if mapCallArgumentSlots(call, fn.Parameters, func(arg CallArgument, i int) bool {
			actual, _ := p.Types.Find(arg.Type)
			formal, _ := p.Types.Find(fn.Parameters[i].Type)
			if actual.Kind == TypeArray && formal.Kind == TypeArray && !p.sameArrayShape(actual.ID, formal.ID) && !p.fixedToSlice(actual.ID, formal.ID) {
				mismatch = true
			}
			return true
		}) && mismatch {
			d := parsedCallDiagnostic(call.Origin, "ARRAY_TYPE_MISMATCH", "no applicable overload accepts the array argument")
			return &d
		}
	}
	return nil
}
