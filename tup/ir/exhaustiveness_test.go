package ir

import "testing"

func TestSwitchRequiresElseForInferredEmptyErrorUnion(t *testing.T) {
	typ := Type{
		ID:               TypeID(3),
		Kind:             TypeUnion,
		ErrorPlaceholder: true,
		Origin:           testOrigin(),
	}
	if !typ.SwitchRequiresElse(nil) {
		t.Fatal("empty inferred error union must require else")
	}
}

func TestSwitchDoesNotRequireElseWhenConcreteUnionIsCovered(t *testing.T) {
	typ := Type{
		ID:       TypeID(3),
		Kind:     TypeUnion,
		Elements: []TypeID{TypeID(1), TypeID(2)},
		Origin:   testOrigin(),
	}
	if typ.SwitchRequiresElse([]TypeID{TypeID(1), TypeID(2)}) {
		t.Fatal("fully covered finite union must not require else")
	}
	if !typ.SwitchRequiresElse([]TypeID{TypeID(1)}) {
		t.Fatal("partially covered finite union must require else")
	}
}
