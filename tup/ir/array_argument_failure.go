package ir

import "slices"

// ArrayArgumentFailure ends only the current call's argument evaluation.
// Drop Inner and Partial first, then the RestPrefix entries, then Release in order.
// Indices identify zero-based written arguments, not formal slots or template definitions.
// Borrowed locals remain live; any enclosing scope exit is separate.
type ArrayArgumentFailure struct {
	Call       ExprID
	Argument   int
	Inner      []ArrayFailureFrame
	Partial    ArrayBuildExit
	RestPrefix *RestPack // Count is the initialized prefix, not the full pack.
	Release    []int
}

// PlanArrayArgumentFailure handles a directly constructed array at a
// resolved call. An optional operand path identifies an interrupted child
// literal. Capacity is supplied once, as in ArrayStoragePlan.Bind.
func (p IndexedProgram) PlanArrayArgumentFailure(id ExprID, index int, path []int, request int64, limit, completed uint64) (ArrayArgumentFailure, bool) {
	var none ArrayArgumentFailure
	call, ok := p.Calls.Find(id)
	if !ok {
		return none, false
	}
	plan, failure, ok := p.argumentBuild(call, index)
	if !ok {
		return none, false
	}
	bounds, ok := plan.bindCounts(request, limit)
	if !ok {
		return none, false
	}
	count := completed
	if len(path) > 0 {
		if path[0] < 0 {
			return none, false
		}
		count = uint64(path[0])
	}
	partial, ok := bounds.Exit(count, false)
	if !ok {
		return none, false
	}
	var inner []ArrayFailureFrame
	if len(path) > 0 {
		inner, ok = p.nestedFailureFrames(plan.Owner, call.Arguments[index].Array.Init, path, completed)
		if !ok {
			return none, false
		}
	}
	failure.Inner, failure.Partial = inner, partial
	return failure, true
}

func (p IndexedProgram) argumentBuild(call CallExpr, index int) (ArrayStoragePlan, ArrayArgumentFailure, bool) {
	var none ArrayStoragePlan
	if !call.Valid() || call.Curry || index < 0 || index >= len(call.Arguments) {
		return none, ArrayArgumentFailure{}, false
	}
	target := call.Arguments[index]
	if target.Array == nil || target.Array.Init == nil {
		return none, ArrayArgumentFailure{}, false
	}
	var selected ResolvedCallPlan
	var ok bool
	if call.Indirect != nil {
		if call.Indirect.Owner != target.Array.Owner {
			return none, ArrayArgumentFailure{}, false
		}
		selected, ok = p.ResolveParameterCall(call)
	} else {
		result := p.FindCallCandidatesWithResolution(call)
		if len(result.Functions) != 1 || result.OverloadAmbiguity != nil {
			return none, ArrayArgumentFailure{}, false
		}
		for _, binding := range result.GenericBindings {
			if binding.Candidate == result.Functions[0] && binding.Deferred {
				return none, ArrayArgumentFailure{}, false
			}
		}
		selected, ok = p.ResolveCallPlan(call, result.Functions[0])
	}
	if !ok || len(selected.Arguments) != len(call.Arguments) {
		return none, ArrayArgumentFailure{}, false
	}
	failure := ArrayArgumentFailure{Call: call.ID, Argument: index}
	var end uint32
	for i, arg := range call.Arguments {
		temporary := false
		switch {
		case arg.Array != nil:
			if arg.Array.Owner != target.Array.Owner || !p.validArrayOperand(call, arg) {
				return none, ArrayArgumentFailure{}, false
			}
			temporary = arg.Array.Init != nil
		case arg.FromCall.Valid():
			child, found := p.Calls.Find(arg.FromCall)
			if !found || !p.validNestedResult(call, child, arg, end) {
				return none, ArrayArgumentFailure{}, false
			}
			end = child.Origin.Primary.End
			t, found := p.Types.Find(arg.Type)
			if !found {
				return none, ArrayArgumentFailure{}, false
			}
			temporary = t.Kind == TypeArray || p.isArrayUnion(arg.Type)
		}
		if i > index {
			continue
		}
		// Commit each completed rest value to its slot immediately. The pack
		// takes a temporary or retains a borrowed value, never both. The
		// interrupted operand itself has not reached its slot.
		if pack := selected.Rest; pack != nil && selected.Arguments[i].Parameter == pack.Parameter {
			if failure.RestPrefix == nil {
				failure.RestPrefix = &RestPack{Parameter: pack.Parameter, Element: pack.Element}
			}
			if i < index {
				failure.RestPrefix.Count++
			}
		} else if i < index && temporary {
			failure.Release = append(failure.Release, i)
		}
	}
	slices.Reverse(failure.Release)
	// Use the source array, never its adapted slice. A template can occur
	// twice at one call, so the evaluation identity is (call, index).
	plan, ok := p.planArrayInit(target.Array.Owner, target.Type, target.Array.Init, call.Origin.Primary, false)
	if !ok {
		return none, ArrayArgumentFailure{}, false
	}
	return plan, failure, true
}
