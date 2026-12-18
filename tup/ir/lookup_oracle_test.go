package ir

import (
	"reflect"
	"slices"
	"testing"
)

// Keep the raw slice resolver as a control, including failures and ordering.
func compareLookup(t *testing.T, slow IndexedProgram) {
	t.Helper()
	fast := slow
	fast.Declarations = slices.Clone(slow.Declarations)
	slices.Reverse(fast.Declarations)
	for _, c := range slow.Calls {
		want, got := slow.FindCallCandidatesWithResolution(c), fast.FindCallCandidatesWithResolution(c)
		ids := slow.FindCallCandidates(c)
		if !reflect.DeepEqual(ids, fast.FindCallCandidates(c)) || !reflect.DeepEqual(want, got) {
			t.Fatalf("call %+v: want %+v got %+v", c, want, got)
		}
		for _, id := range ids {
			a, ok := slow.ResolveCallPlan(want.Call, id)
			b, found := fast.ResolveCallPlan(got.Call, id)
			if ok != found || !reflect.DeepEqual(a, b) {
				t.Fatalf("call %+v candidate %v: %v %+v vs %v %+v", c, id, ok, a, found, b)
			}
		}
	}
}
