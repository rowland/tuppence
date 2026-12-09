package ir

import (
	"slices"
	"testing"
)

func TestGenericDefaultBindingCompletion(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, "identity[t] = fn(a: t, b: t) t { a }\n")
	f := &p.Functions[0]
	f.Parameters[1].Default = 1
	p.Defaults = append(p.Defaults, Default{ID: 1, Expression: 1, Scope: 1, Origin: testOrigin()})
	call := CallExpr{ID: 1, Scope: 1, Name: "identity", Arguments: []CallArgument{{Type: 100}}, Origin: testOrigin()}
	for _, curry := range []bool{false, true} {
		call.Curry = curry
		binding, ok := p.BindGenericCallArguments(call, f.ID)
		if !ok || binding.Deferred != curry || !slices.Equal(binding.TypeArguments, []TypeID{100}) {
			t.Errorf("curry=%v: binding=%+v ok=%v", curry, binding, ok)
		}
		got := p.FindCallCandidatesWithResolution(call)
		if len(got.GenericBindings) != 1 || got.GenericBindings[0].Deferred != curry || !slices.Equal(got.GenericBindings[0].TypeArguments, []TypeID{100}) {
			t.Errorf("curry=%v: candidates=%+v", curry, got)
		}
	}
}
