package ir

import "slices"

// A slice view preserves the backing owner. This is a directional argument
// adaptation, not type equality or a change to the producer's shape.
func (p IndexedProgram) fixedToSlice(source, target TypeID) bool {
	a, ok := p.findType(source)
	if !ok || a.Kind != TypeArray || !a.FixedLength {
		return false
	}
	b, ok := p.findType(target)
	return ok && b.Kind == TypeArray && !b.FixedLength && a.Element == b.Element
}

func (p IndexedProgram) needsBoundaryAdaptation(call CallExpr, fn Function) bool {
	adapted := false
	mapCallArgumentSlots(call, fn.Parameters, func(arg CallArgument, i int) bool {
		target := fn.Parameters[i].Type
		formal, _ := p.findType(target)
		switch formal.Kind {
		case TypeArray:
			adapted = p.fixedToSlice(arg.Type, target)
		case TypeUnion:
			adapted = arg.Type.Valid() && !p.passesUnchanged(arg.Type, target) && p.fitsUnion(arg.Type, target)
		}
		return !adapted
	})
	return adapted
}

// Among applicable concrete overloads, prefer a match that needs neither
// union admission nor a slice view. Do not count or order adaptations.
func (p IndexedProgram) preferExactArguments(call CallExpr, ids []FunctionID) []FunctionID {
	if len(ids) < 2 {
		return ids
	}
	var adapted []FunctionID
	exact := false
	for _, id := range ids {
		fn, _ := p.findFunction(id)
		if fn.Generic || fn.Any {
			continue
		}
		if p.needsBoundaryAdaptation(call, fn) {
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
	for position := range p.visibleFunctions(call) {
		fn := p.functionAt(position)
		if fn.Generic || fn.Any {
			continue
		}
		mismatch := false
		if mapCallArgumentSlots(call, fn.Parameters, func(arg CallArgument, i int) bool {
			actual, _ := p.findType(arg.Type)
			formal, _ := p.findType(fn.Parameters[i].Type)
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
