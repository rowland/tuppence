package ir

import (
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/source"
)

func TestCollectTypeDeclarationsRecursivelyCollectsStructuredMembers(t *testing.T) {
	ref := func(name string, offset int) *ast.TypeReference {
		return ast.NewTypeReference(nil, ast.NewTypeIdentifier(name, nil, int32(offset), int32(len(name))), nil, int32(offset), int32(len(name)))
	}
	arrayOfArrays := ast.NewDynamicArrayType(ast.NewDynamicArrayType(ref("Int", 20)))
	nestedUnion := ast.NewUnionType([]ast.UnionMemberType{ref("Bool", 30), arrayOfArrays})
	nestedTuple := ast.NewTupleType([]ast.TupleTypeMemberNode{
		ast.NewTupleTypeMember(nil, nestedUnion),
		ast.NewTupleTypeMember(nil, ast.NewDynamicArrayType(ref("String", 40))),
	})
	root := ast.NewTypeTuple(ast.NewTupleType([]ast.TupleTypeMemberNode{
		ast.NewTupleTypeMember(nil, nestedTuple),
		ast.NewTupleTypeMember(nil, ref("Float", 50)),
	}))

	collected := CollectTypeDeclarations(ModuleID(1), ScopeID(1), FileID(1), DeclID(10), []*ast.TypeDeclaration{
		ast.NewTypeDeclaration(ast.NewTypeDeclarationLHS(nil, ast.NewTypeIdentifier("Nested", nil, 0, 7), nil), root),
	})
	if len(collected.Diagnostics) != 0 {
		t.Fatalf("recursive structured collection returned diagnostics: %#v", collected.Diagnostics)
	}
	if len(collected.Structured) != 6 {
		t.Fatalf("recursive structured collection must retain every nested type: %#v", collected.Structured)
	}
	if collected.Structured[0].Kind != TypeArray || collected.Structured[1].Kind != TypeArray || collected.Structured[2].Kind != TypeUnion || collected.Structured[3].Kind != TypeArray || collected.Structured[4].Kind != TypeTuple || collected.Structured[5].Kind != TypeTuple {
		t.Fatalf("nested structured types must be collected deterministically: %#v", collected.Structured)
	}
	if got := collected.Structured[2].ElementOrder; len(got) != 2 || got[0].Reference == 0 || got[1].Type != collected.Structured[1].ID {
		t.Fatalf("union members must preserve source order: %#v", got)
	}
	if got := collected.Structured[4].ElementOrder; len(got) != 2 || got[0].Type != collected.Structured[2].ID || got[1].Type != collected.Structured[3].ID {
		t.Fatalf("nested tuple members must preserve source order: %#v", got)
	}
	if got := collected.Structured[5].ElementOrder; len(got) != 2 || got[0].Type != collected.Structured[4].ID || got[1].Reference == 0 {
		t.Fatalf("root tuple members must preserve source order: %#v", got)
	}
	program := IndexedProgram{
		Scopes: ScopeTable{
			{ID: ScopeID(0x80000001), Module: ModuleID(1), Kind: ScopeProlog, Origin: testOrigin()},
			{ID: ScopeID(1), Parent: ScopeID(0x80000001), Module: ModuleID(1), Kind: ScopeModule, Initial: true, Origin: testOrigin()},
			{ID: ScopeID(2), Module: ModuleID(2), Kind: ScopeModule, Origin: testOrigin()},
		},
		ImportAliases: ImportAliasTable{
			{Scope: ScopeID(1), LocalName: "Int", Module: ModuleID(2), Declaration: DeclID(20), Origin: testOrigin()},
			{Scope: ScopeID(1), LocalName: "Bool", Module: ModuleID(2), Declaration: DeclID(21), Origin: testOrigin()},
			{Scope: ScopeID(1), LocalName: "String", Module: ModuleID(2), Declaration: DeclID(22), Origin: testOrigin()},
			{Scope: ScopeID(1), LocalName: "Float", Module: ModuleID(2), Declaration: DeclID(23), Origin: testOrigin()},
		},
		Declarations: DeclarationTable{
			{ID: DeclID(20), Scope: ScopeID(2), Name: "Int", Kind: DeclType, Exported: true, Origin: testOrigin()},
			{ID: DeclID(21), Scope: ScopeID(2), Name: "Bool", Kind: DeclType, Exported: true, Origin: testOrigin()},
			{ID: DeclID(22), Scope: ScopeID(2), Name: "String", Kind: DeclType, Exported: true, Origin: testOrigin()},
			{ID: DeclID(23), Scope: ScopeID(2), Name: "Float", Kind: DeclType, Exported: true, Origin: testOrigin()},
		},
		Types: TypeTable{
			{ID: TypeID(20), Name: "Int", Kind: TypeNominal, Declaration: DeclID(20), HomeModule: ModuleID(2), Origin: testOrigin()},
			{ID: TypeID(21), Name: "Bool", Kind: TypeNominal, Declaration: DeclID(21), HomeModule: ModuleID(2), Origin: testOrigin()},
			{ID: TypeID(22), Name: "String", Kind: TypeNominal, Declaration: DeclID(22), HomeModule: ModuleID(2), Origin: testOrigin()},
			{ID: TypeID(23), Name: "Float", Kind: TypeNominal, Declaration: DeclID(23), HomeModule: ModuleID(2), Origin: testOrigin()},
		},
	}
	if !program.InstallCollectedTypeDeclarations(ModuleID(1), collected) {
		t.Fatalf("recursive structured declarations must install: diagnostics=%#v", program.Diagnostics)
	}
	if len(program.Types) != 10 || len(program.Aliases) != 1 || program.Aliases[0].Target != TypeID(11) {
		t.Fatalf("recursive installation must materialize child types without child aliases: types=%d aliases=%#v", len(program.Types), program.Aliases)
	}
	dump := program.Dump()
	if dump != program.Dump() {
		t.Fatal("recursive semantic dump must be deterministic")
	}
	if !strings.Contains(dump, "aliases:\n  declaration=11 target=11\n") || !strings.Contains(dump, "fixed_length=false length=0") || strings.Index(dump, "types:\n") > strings.Index(dump, "aliases:\n") {
		t.Fatalf("recursive semantic dump must include stable child types and aliases: %q", dump)
	}
}

func TestInstallCollectedTypeDeclarationsCreatesAliases(t *testing.T) {
	lhs := ast.NewTypeDeclarationLHS(nil, ast.NewTypeIdentifier("Alias", nil, 0, 5), nil)
	rhs := ast.NewTypeReference(nil, ast.NewTypeIdentifier("Int", nil, 8, 3), nil, 8, 3)
	collected := CollectTypeDeclarations(ModuleID(1), ScopeID(1), FileID(1), DeclID(0), []*ast.TypeDeclaration{ast.NewTypeDeclaration(lhs, rhs)})
	prolog := ScopeID(0x80000001)
	program := IndexedProgram{
		Scopes: ScopeTable{
			{ID: prolog, Module: ModuleID(1), Kind: ScopeProlog, Origin: testOrigin()},
			{ID: ScopeID(1), Parent: prolog, Module: ModuleID(1), Kind: ScopeModule, Initial: true, Origin: testOrigin()},
			{ID: ScopeID(2), Module: ModuleID(2), Kind: ScopeModule, Origin: testOrigin()},
		},
		ImportAliases: ImportAliasTable{{Scope: ScopeID(1), LocalName: "Int", Module: ModuleID(2), Declaration: DeclID(20), Origin: testOrigin()}},
		Declarations:  DeclarationTable{{ID: DeclID(20), Scope: ScopeID(2), Name: "Int", Kind: DeclType, Exported: true, Origin: testOrigin()}},
		Types:         TypeTable{{ID: TypeID(20), Name: "Int", Kind: TypeNominal, Declaration: DeclID(20), HomeModule: ModuleID(2), Origin: testOrigin()}},
	}
	if !program.InstallCollectedTypeDeclarations(ModuleID(1), collected) || len(program.Aliases) != 1 || program.Aliases[0].Declaration != DeclID(1) || program.Aliases[0].Target != TypeID(20) {
		t.Fatalf("resolved type declaration must create an alias: %#v", program)
	}
	arrayRHS := ast.NewDynamicArrayType(ast.NewTypeReference(nil, ast.NewTypeIdentifier("Int", nil, 8, 3), nil, 8, 3))
	arrayCollected := CollectTypeDeclarations(ModuleID(1), ScopeID(1), FileID(1), DeclID(30), []*ast.TypeDeclaration{ast.NewTypeDeclaration(ast.NewTypeDeclarationLHS(nil, ast.NewTypeIdentifier("Bytes", nil, 0, 5), nil), arrayRHS)})
	if !program.InstallCollectedTypeDeclarations(ModuleID(1), arrayCollected) || len(program.Aliases) != 2 || len(program.Types) != 2 || program.Aliases[1].Target != TypeID(31) || program.Types[1].Element != TypeID(20) {
		t.Fatalf("dynamic array declaration must resolve its element and create an alias: %#v", program)
	}
	collision := CollectedTypeDeclarations{
		Declarations: DeclarationTable{{ID: DeclID(100), Scope: ScopeID(1), Name: "Collision", Kind: DeclType, Origin: testOrigin()}},
		Entries:      []ScopeEntry{{Name: "Collision", Declaration: DeclID(100)}},
		Structured: []CollectedStructuredType{
			{ID: TypeID(101), Declaration: DeclID(100), Kind: TypeArray, Origin: testOrigin()},
			{ID: TypeID(101), Declaration: DeclID(100), Kind: TypeTuple, Origin: testOrigin()},
		},
	}
	if program.InstallCollectedTypeDeclarations(ModuleID(1), collision) {
		t.Fatal("structured type installation must reject duplicate child type IDs")
	}
}

func TestCollectTypeDeclarationsBuildsScopeEntries(t *testing.T) {
	first := ast.NewTypeDeclarationLHS(nil, ast.NewTypeIdentifier("Int", nil, 4, 3), nil)
	second := ast.NewTypeDeclarationLHS(nil, ast.NewTypeIdentifier("Answer", nil, 12, 6), nil)
	rhs := ast.NewTypeReference(nil, ast.NewTypeIdentifier("Int", nil, 20, 3), nil, 20, 3)
	collected := CollectTypeDeclarations(ModuleID(1), ScopeID(1), FileID(7), DeclID(10), []*ast.TypeDeclaration{
		ast.NewTypeDeclaration(first, rhs),
		ast.NewTypeDeclaration(second, rhs),
	})
	if len(collected.Diagnostics) != 0 || len(collected.Declarations) != 2 || len(collected.Entries) != 2 || len(collected.References) != 2 {
		t.Fatalf("type declaration collection returned unexpected results: %#v", collected)
	}
	if collected.Declarations[0].ID != DeclID(11) || collected.Declarations[0].Name != "Int" || collected.Declarations[0].Scope != ScopeID(1) || collected.Entries[1].Declaration != DeclID(12) {
		t.Fatalf("collected declarations lost semantic identity: %#v", collected)
	}
	if collected.Declarations[1].Origin.Primary.File != FileID(7) || collected.Declarations[1].Origin.Primary.Start != 12 || collected.Declarations[1].Origin.Primary.End != 23 {
		t.Fatalf("collected declaration lost source span: %#v", collected.Declarations[1])
	}
	newType := CollectTypeDeclarations(ModuleID(1), ScopeID(1), FileID(7), DeclID(20), []*ast.TypeDeclaration{ast.NewTypeDeclaration(first, ast.NewNilableType(nil))})
	if len(newType.Types) != 0 || len(newType.Diagnostics) != 1 || newType.Diagnostics[0].Code != "TYPE_BODY_UNSUPPORTED" {
		t.Fatalf("structured declaration bodies must be reported explicitly: %#v", newType)
	}
	arrayRHS := ast.NewDynamicArrayType(ast.NewTypeReference(nil, ast.NewTypeIdentifier("Int", nil, 24, 3), nil, 24, 3))
	arrayType := CollectTypeDeclarations(ModuleID(1), ScopeID(1), FileID(7), DeclID(30), []*ast.TypeDeclaration{ast.NewTypeDeclaration(second, arrayRHS)})
	if len(arrayType.Diagnostics) != 0 || len(arrayType.Structured) != 1 || len(arrayType.References) != 1 || arrayType.Structured[0].ID != TypeID(31) {
		t.Fatalf("dynamic array declarations must retain pending element resolution: %#v", arrayType)
	}
	fixedRHS := ast.NewFixedSizeArrayType(ast.NewTypeReference(nil, ast.NewTypeIdentifier("Int", nil, 24, 3), nil, 24, 3), ast.NewDecimalLiteral("4", 4, nil, 28, 1))
	fixedType := CollectTypeDeclarations(ModuleID(1), ScopeID(1), FileID(7), DeclID(40), []*ast.TypeDeclaration{ast.NewTypeDeclaration(second, fixedRHS)})
	if len(fixedType.Diagnostics) != 0 || len(fixedType.Structured) != 1 || !fixedType.Structured[0].FixedLength || fixedType.Structured[0].Length != 4 {
		t.Fatalf("fixed array declarations must retain validated lengths: %#v", fixedType)
	}
	tupleRHS := ast.NewTypeTuple(ast.NewTupleType([]ast.TupleTypeMemberNode{
		ast.NewTupleTypeMember(nil, ast.NewTypeReference(nil, ast.NewTypeIdentifier("Int", nil, 32, 3), nil, 32, 3)),
		ast.NewTupleTypeMember(nil, ast.NewTypeReference(nil, ast.NewTypeIdentifier("Int", nil, 37, 3), nil, 37, 3)),
	}))
	tupleType := CollectTypeDeclarations(ModuleID(1), ScopeID(1), FileID(7), DeclID(50), []*ast.TypeDeclaration{ast.NewTypeDeclaration(second, tupleRHS)})
	if len(tupleType.Diagnostics) != 0 || len(tupleType.Structured) != 1 || tupleType.Structured[0].Kind != TypeTuple || len(tupleType.Structured[0].ElementReferences) != 2 {
		t.Fatalf("tuple declarations must retain member references: %#v", tupleType)
	}
	unionRHS := ast.NewUnionType([]ast.UnionMemberType{
		ast.NewTypeReference(nil, ast.NewTypeIdentifier("Int", nil, 42, 3), nil, 42, 3),
		ast.NewTypeReference(nil, ast.NewTypeIdentifier("Bool", nil, 47, 4), nil, 47, 4),
	})
	unionType := CollectTypeDeclarations(ModuleID(1), ScopeID(1), FileID(8), DeclID(51), []*ast.TypeDeclaration{ast.NewTypeDeclaration(second, unionRHS)})
	if len(unionType.Diagnostics) != 0 || len(unionType.Structured) != 1 || unionType.Structured[0].Kind != TypeUnion || len(unionType.Structured[0].ElementReferences) != 2 {
		t.Fatalf("union declarations must retain member references: %#v", unionType)
	}
	nestedTuple := ast.NewTypeTuple(ast.NewTupleType([]ast.TupleTypeMemberNode{
		ast.NewTupleTypeMember(nil, ast.NewDynamicArrayType(ast.NewTypeReference(nil, ast.NewTypeIdentifier("Int", nil, 55, 3), nil, 55, 3))),
	}))
	nested := CollectTypeDeclarations(ModuleID(1), ScopeID(1), FileID(9), DeclID(52), []*ast.TypeDeclaration{ast.NewTypeDeclaration(second, nestedTuple)})
	if len(nested.Diagnostics) != 0 || len(nested.Structured) != 2 || nested.Structured[0].Kind != TypeArray || nested.Structured[1].Kind != TypeTuple || len(nested.Structured[1].ElementTypes) != 1 {
		t.Fatalf("tuple declarations must retain nested structured members: %#v", nested)
	}
	nestedUnion := ast.NewUnionType([]ast.UnionMemberType{
		ast.NewTypeReference(nil, ast.NewTypeIdentifier("Int", nil, 60, 3), nil, 60, 3),
		ast.NewDynamicArrayType(ast.NewTypeReference(nil, ast.NewTypeIdentifier("Bool", nil, 65, 4), nil, 65, 4)),
	})
	nestedUnionCollected := CollectTypeDeclarations(ModuleID(1), ScopeID(1), FileID(10), DeclID(53), []*ast.TypeDeclaration{ast.NewTypeDeclaration(second, nestedUnion)})
	if len(nestedUnionCollected.Diagnostics) != 0 || len(nestedUnionCollected.Structured) != 2 || nestedUnionCollected.Structured[0].Kind != TypeArray || nestedUnionCollected.Structured[1].Kind != TypeUnion || len(nestedUnionCollected.Structured[1].ElementOrder) != 2 {
		t.Fatalf("union declarations must retain nested structured members: %#v", nestedUnionCollected)
	}
	nestedTupleValue := ast.NewTupleType([]ast.TupleTypeMemberNode{
		ast.NewTupleTypeMember(nil, ast.NewTypeReference(nil, ast.NewTypeIdentifier("Int", nil, 72, 3), nil, 72, 3)),
	})
	nestedTupleDecl := ast.NewTypeTuple(ast.NewTupleType([]ast.TupleTypeMemberNode{
		ast.NewTupleTypeMember(nil, nestedTupleValue),
	}))
	nestedTupleCollected := CollectTypeDeclarations(ModuleID(1), ScopeID(1), FileID(11), DeclID(54), []*ast.TypeDeclaration{ast.NewTypeDeclaration(second, nestedTupleDecl)})
	if len(nestedTupleCollected.Diagnostics) != 0 || len(nestedTupleCollected.Structured) != 2 || nestedTupleCollected.Structured[0].Kind != TypeTuple || nestedTupleCollected.Structured[1].Kind != TypeTuple {
		t.Fatalf("tuple declarations must retain nested tuples: %#v", nestedTupleCollected)
	}
	malformedUnion := ast.NewUnionType(nil)
	malformedUnion.SetPos(source.NewSource(nil, "nested.tup"), 20, 5)
	malformed := ast.NewTypeTuple(ast.NewTupleType([]ast.TupleTypeMemberNode{
		ast.NewTupleTypeMember(nil, malformedUnion),
	}))
	malformedCollected := CollectTypeDeclarations(ModuleID(1), ScopeID(1), FileID(12), DeclID(55), []*ast.TypeDeclaration{ast.NewTypeDeclaration(second, malformed)})
	if len(malformedCollected.Diagnostics) != 1 || malformedCollected.Diagnostics[0].Code != "TYPE_BODY_INVALID" || malformedCollected.Diagnostics[0].Origin.Primary.Start != 20 || malformedCollected.Diagnostics[0].Origin.Primary.End != 25 {
		t.Fatalf("malformed nested unions must produce deterministic diagnostics: %#v", malformedCollected.Diagnostics)
	}
	p, invalid := BuildIndexedProgram([]string{"main.tup"}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}, PrologConfig{})
	p.Declarations = append(p.Declarations, Declaration{ID: 20, Scope: 1, Kind: DeclType, Name: "Seed", Origin: testOrigin()})
	p.Types = append(p.Types, Type{ID: 20, Kind: TypeNominal, Name: "Seed", Declaration: 20, HomeModule: 1, Origin: testOrigin()})
	seed := ast.NewTypeReference(nil, ast.NewTypeIdentifier("Seed", nil, 20, 4), nil, 20, 4)
	installable := CollectTypeDeclarations(1, 1, 1, 10, []*ast.TypeDeclaration{ast.NewTypeDeclaration(first, seed), ast.NewTypeDeclaration(second, seed)})
	if len(invalid) != 0 || !p.InstallCollectedTypeDeclarations(1, installable) || !p.Valid() || len(p.Declarations) != 3 || len(p.Scopes[1].Entries) != 2 {
		t.Fatalf("resolved declarations must be installed in the module initial scope:\n%s", p.Dump())
	}
	if p.InstallCollectedTypeDeclarations(1, installable) {
		t.Fatal("declaration installation must reject duplicate names and IDs")
	}
}
