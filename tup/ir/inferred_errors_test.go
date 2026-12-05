package ir

import "testing"

func TestApplyInferredErrorTypesPreservesOpenUnion(t *testing.T) {
	program := &IndexedProgram{Types: TypeTable{
		{ID: TypeID(1), Kind: TypeNominal, Name: "Int", Declaration: DeclID(1), HomeModule: ModuleID(1), Origin: testOrigin()},
		{ID: TypeID(2), Kind: TypeNominal, Name: "IOError", Declaration: DeclID(2), HomeModule: ModuleID(1), Origin: testOrigin()},
		{ID: TypeID(3), Kind: TypeUnion, Elements: []TypeID{TypeID(1)}, ErrorPlaceholder: true, Origin: testOrigin()},
	}}
	if !program.ApplyInferredErrorTypes(TypeID(3), []TypeID{TypeID(2), TypeID(2)}) {
		t.Fatal("ApplyInferredErrorTypes returned false")
	}
	union, ok := program.Types.Find(TypeID(3))
	if !ok || !union.ErrorPlaceholder || len(union.Elements) != 2 || union.Elements[0] != TypeID(1) || union.Elements[1] != TypeID(2) {
		t.Fatalf("union = %#v", union)
	}
}

func TestApplyInferredErrorTypesIsAtomic(t *testing.T) {
	program := &IndexedProgram{Types: TypeTable{
		{ID: TypeID(1), Kind: TypeNominal, Name: "Int", Declaration: DeclID(1), HomeModule: ModuleID(1), Origin: testOrigin()},
		{ID: TypeID(2), Kind: TypeUnion, Elements: []TypeID{TypeID(1)}, ErrorPlaceholder: true, Origin: testOrigin()},
	}}
	if program.ApplyInferredErrorTypes(TypeID(2), []TypeID{TypeID(99)}) {
		t.Fatal("invalid inferred error type was accepted")
	}
	union, _ := program.Types.Find(TypeID(2))
	if len(union.Elements) != 1 || union.Elements[0] != TypeID(1) {
		t.Fatalf("union was modified after failed update: %#v", union)
	}
}
