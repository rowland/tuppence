package ir

import "slices"

// ArrayFailurePlan describes abandonment before publication, with no
// escaping array. Discard inner destinations first, then the root, dropping
// only completed prefixes. Finally end the listed local lifetimes. Release is not
// a backing-store free: distinct values may still share storage.
type ArrayFailurePlan struct {
	Owner   FunctionID
	Site    Span
	Inner   []ArrayFailureFrame // Innermost first, before the root Partial.
	Partial ArrayBuildExit
	Release []Span
}

// PlanFailure takes the same once-evaluated capacity and target limit as
// Bind. Completed counts successful stores, excluding the interrupted slot.
func (a ArrayStoragePlan) PlanFailure(p IndexedProgram, request int64, limit, completed uint64) (ArrayFailurePlan, bool) {
	bounds, ok := a.Bind(p, request, limit)
	if !ok {
		return ArrayFailurePlan{}, false
	}
	partial, ok := bounds.Exit(completed, false)
	if !ok {
		return ArrayFailurePlan{}, false
	}
	release, ok := a.failureLocals(p)
	if !ok {
		return ArrayFailurePlan{}, false
	}
	return ArrayFailurePlan{Owner: a.Owner, Site: a.Site, Partial: partial, Release: release}, true
}

// The checked build site fixes the live prefix without requiring outcomes
// of tests that have not run. Earlier guards have already fallen through;
// only the current guard's enclosing blocks can contribute branch locals.
func (a ArrayStoragePlan) failureLocals(p IndexedProgram) ([]Span, bool) {
	fn, ok := p.Functions.Find(a.Owner)
	if !ok {
		return nil, false
	}
	d, ok := p.Declarations.Find(fn.Declaration)
	if !ok || !p.validArrayLocals(fn, d.Scope) || !p.validArrayGuards(fn, d.Scope) {
		return nil, false
	}
	var release []Span
	for i := len(fn.ArrayLocals) - 1; i >= 0; i-- {
		site := fn.ArrayLocals[i].site()
		// A normal tail can materialize a literal template defined before
		// later locals. Its evaluation still follows every top-level binding.
		if (a.Local || a.Guard.Valid()) && site.End > a.Site.Start {
			continue
		}
		if fn.inGuard(site) && !a.Guard.contains(site) {
			continue
		}
		release = append(release, site)
	}
	return release, true
}

// ArrayFailureFrame abandons one child before its parent has stored it.
type ArrayFailureFrame struct {
	Site    Span
	Array   TypeID
	Partial ArrayBuildExit
}

// PlanNestedFailure follows zero-based source operands, not expanded fill
// slots. Each ancestor completed exactly the operands preceding the active
// child. Completed counts stores in the innermost unpublished destination.
func (a ArrayStoragePlan) PlanNestedFailure(p IndexedProgram, path []int, completed uint64) (ArrayFailurePlan, bool) {
	if len(path) == 0 || path[0] < 0 {
		return ArrayFailurePlan{}, false
	}
	failure, ok := a.PlanFailure(p, 0, 0, uint64(path[0]))
	if !ok {
		return ArrayFailurePlan{}, false
	}
	failure.Inner, ok = p.nestedFailureFrames(a.Owner, a.sourceInit(p), path, completed)
	if !ok {
		return ArrayFailurePlan{}, false
	}
	return failure, true
}

func (p IndexedProgram) nestedFailureFrames(owner FunctionID, init *ArrayInit, path []int, completed uint64) ([]ArrayFailureFrame, bool) {
	var frames []ArrayFailureFrame
	for depth, index := range path {
		if init == nil || index < 0 || index >= len(init.Elements) {
			return nil, false
		}
		e := init.Elements[index]
		init = e.Nested
		if init == nil || init.Generator != nil {
			return nil, false
		}
		child, ok := p.planArrayInit(owner, e.Type, init, e.Origin.Primary, false)
		if !ok {
			return nil, false
		}
		count := completed
		if depth+1 < len(path) {
			next := path[depth+1]
			if next < 0 {
				return nil, false
			}
			count = uint64(next)
		}
		bounds, ok := child.bindCounts(0, 0)
		if !ok {
			return nil, false
		}
		partial, ok := bounds.Exit(count, false)
		if !ok {
			return nil, false
		}
		frames = append(frames, ArrayFailureFrame{Site: child.Site, Array: e.Type, Partial: partial})
	}
	slices.Reverse(frames)
	return frames, true
}

// A checked plan's evaluation site may differ from its template origin.
func (a ArrayStoragePlan) sourceInit(p IndexedProgram) *ArrayInit {
	fn, ok := p.Functions.Find(a.Owner)
	if !ok {
		return nil
	}
	if a.Local {
		if l := fn.arrayLocal(a.Site.Start); l != nil {
			return &l.Init
		}
		return nil
	}
	if !a.Guard.Valid() {
		return fn.BodyArray
	}
	for _, g := range fn.ArrayGuards {
		if g.Site == a.Guard {
			return g.Init
		}
	}
	return nil
}
