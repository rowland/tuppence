package ir

import "testing"

func TestIndexedProgramRejectsNominalTypeWithWrongDeclarationKind(t *testing.T) {
	program := IndexedProgram{
		Modules: ModuleTable{
			{ID: ModuleID(1), Name: "bar", Origin: testOrigin()},
		},
		Types: TypeTable{
			{ID: TypeID(1), Name: "T", Kind: TypeNominal, Declaration: DeclID(1), HomeModule: ModuleID(1), Origin: testOrigin()},
		},
		Scopes: ScopeTable{
			{ID: ScopeID(1), Module: ModuleID(1), Kind: ScopeModule, Origin: testOrigin()},
		},
		Declarations: DeclarationTable{
			{ID: DeclID(1), Scope: ScopeID(1), Name: "T", Kind: DeclValue, Origin: testOrigin()},
		},
	}
	if program.Valid() {
		t.Fatal("nominal type backed by a value declaration must be invalid")
	}
}

func TestIndexedProgramRejectsNominalTypeWithWrongHomeModule(t *testing.T) {
	program := IndexedProgram{
		Modules: ModuleTable{
			{ID: ModuleID(1), Name: "bar", Origin: testOrigin()},
			{ID: ModuleID(2), Name: "other", Origin: testOrigin()},
		},
		Types: TypeTable{
			{ID: TypeID(1), Name: "T", Kind: TypeNominal, Declaration: DeclID(1), HomeModule: ModuleID(2), Origin: testOrigin()},
		},
		Scopes: ScopeTable{
			{ID: ScopeID(1), Module: ModuleID(1), Kind: ScopeModule, Origin: testOrigin()},
		},
		Declarations: DeclarationTable{
			{ID: DeclID(1), Scope: ScopeID(1), Name: "T", Kind: DeclType, Origin: testOrigin()},
		},
	}
	if program.Valid() {
		t.Fatal("nominal type with a mismatched home module must be invalid")
	}
}

func TestIndexedProgramValidatesGeneratedConstructorShape(t *testing.T) {
	program := IndexedProgram{
		Modules: ModuleTable{{ID: ModuleID(1), Name: "main", Files: []FileID{FileID(1)}, Origin: testOrigin()}},
		Types: TypeTable{
			{ID: TypeID(1), Kind: TypeTuple, Elements: []TypeID{TypeID(20)}, ElementNames: []string{"value"}, DefaultConstructor: DeclID(2), Origin: testOrigin()},
			{ID: TypeID(20), Name: "Int", Kind: TypeNominal, Declaration: DeclID(20), HomeModule: ModuleID(1), Origin: testOrigin()},
		},
		Scopes: ScopeTable{{ID: ScopeID(1), Module: ModuleID(1), Kind: ScopeModule, Entries: []ScopeEntry{{Name: "new", Declaration: DeclID(2)}}, Origin: testOrigin()}},
		Declarations: DeclarationTable{
			{ID: DeclID(1), Scope: ScopeID(1), Name: "Foo", Kind: DeclType, Origin: testOrigin()},
			{ID: DeclID(2), Scope: ScopeID(1), Name: "new", Kind: DeclFunction, OwnerType: DeclID(1), Origin: testOrigin()},
			{ID: DeclID(20), Scope: ScopeID(1), Name: "Int", Kind: DeclType, Origin: testOrigin()},
		},
		Functions: FunctionTable{{ID: FunctionID(3), Declaration: DeclID(2), Parameters: []FunctionParameter{{Name: "value", Type: TypeID(20)}}, Result: TypeID(1), Effect: EffectPure, GeneratedConstructor: true, Origin: testOrigin()}},
	}
	if !program.Valid() {
		t.Fatal("field-matching generated constructor must be valid")
	}

	program.Functions[0].Parameters = nil
	if program.Valid() {
		t.Fatal("a field-bearing type must not accept a zero-arity generated constructor")
	}
}

func TestIndexedProgramAllowsZeroFieldGeneratedConstructor(t *testing.T) {
	program := IndexedProgram{
		Modules: ModuleTable{{ID: ModuleID(1), Name: "main", Files: []FileID{FileID(1)}, Origin: testOrigin()}},
		Types:   TypeTable{{ID: TypeID(1), Kind: TypeTuple, Elements: []TypeID{}, DefaultConstructor: DeclID(2), Origin: testOrigin()}},
		Scopes:  ScopeTable{{ID: ScopeID(1), Module: ModuleID(1), Kind: ScopeModule, Origin: testOrigin()}},
		Declarations: DeclarationTable{
			{ID: DeclID(1), Scope: ScopeID(1), Name: "Empty", Kind: DeclType, Origin: testOrigin()},
			{ID: DeclID(2), Scope: ScopeID(1), Name: "new", Kind: DeclFunction, OwnerType: DeclID(1), Origin: testOrigin()},
		},
		Functions: FunctionTable{{ID: FunctionID(3), Declaration: DeclID(2), Result: TypeID(1), Effect: EffectPure, GeneratedConstructor: true, Origin: testOrigin()}},
	}
	if !program.Valid() {
		t.Fatal("zero-field type must accept a zero-arity generated constructor")
	}
}

func TestIndexedProgramRejectsNamedParameterForOrdinalGeneratedConstructor(t *testing.T) {
	program := generatedConstructorTestProgram(t, true)
	program.Functions[0].Parameters[0].Name = "value"
	if program.Valid() {
		t.Fatal("ordinal generated constructor parameters must be positional-only")
	}
}

func TestIndexedProgramRejectsGeneratedConstructorOwnedByAnotherType(t *testing.T) {
	program := generatedConstructorTestProgram(t, true)
	program.Declarations = append(program.Declarations,
		Declaration{ID: DeclID(4), Scope: ScopeID(1), Name: "Other", Kind: DeclType, Origin: testOrigin()},
	)
	program.Declarations[1].OwnerType = DeclID(4)
	if program.Valid() {
		t.Fatal("generated constructor must be owned by the type it constructs")
	}
}

func TestIndexedProgramRejectsUserFunctionAsDefaultConstructor(t *testing.T) {
	program := generatedConstructorTestProgram(t, false)
	if program.Valid() {
		t.Fatal("a user function must not satisfy generated default-constructor provenance")
	}
}

func TestIndexedProgramRejectsUnassociatedGeneratedConstructor(t *testing.T) {
	program := generatedConstructorTestProgram(t, true)
	program.Types[0].DefaultConstructor = 0
	if program.Valid() {
		t.Fatal("generated constructor must be associated with exactly one type")
	}
}

func TestIndexedProgramRejectsGeneratedConstructorAssociatedWithMultipleTypes(t *testing.T) {
	program := generatedConstructorTestProgram(t, true)
	program.Types = append(program.Types, Type{ID: TypeID(2), Kind: TypeTuple, Elements: []TypeID{}, DefaultConstructor: DeclID(2), Origin: testOrigin()})
	if program.Valid() {
		t.Fatal("generated constructor must not be associated with multiple types")
	}
}

func TestIndexedProgramRejectsGeneratedConstructorMetadata(t *testing.T) {
	for _, mutate := range []struct {
		name   string
		mutate func(*Function)
	}{
		{name: "any", mutate: func(function *Function) { function.Any = true }},
		{name: "cast", mutate: func(function *Function) { function.Cast = true }},
		{name: "storage", mutate: func(function *Function) { function.Storage = StorageI32 }},
		{name: "body reference", mutate: func(function *Function) { function.BodyReference = ExprID(4) }},
		{name: "generic parameters", mutate: func(function *Function) { function.GenericParameters = []string{"T"} }},
		{name: "requirements", mutate: func(function *Function) {
			function.Requirements = []OperationRequirement{{Result: TypeID(20), Origin: testOrigin()}}
		}},
		{name: "field requirements", mutate: func(function *Function) {
			function.FieldRequirements = []FieldProjectionRequirement{{Receiver: TypeID(20), Name: "value", Result: TypeID(20), Origin: testOrigin()}}
		}},
	} {
		t.Run(mutate.name, func(t *testing.T) {
			program := generatedConstructorTestProgram(t, true)
			mutate.mutate(&program.Functions[0])
			if program.Valid() {
				t.Fatalf("generated constructor with %s metadata must be invalid", mutate.name)
			}
		})
	}
}

func TestIndexedProgramRejectsGeneratedConstructorWithUnresolvedTupleDeclaration(t *testing.T) {
	program := generatedConstructorTestProgram(t, true)
	program.Declarations[0].ID = DeclID(3)
	program.Declarations[0].Name = "Other"
	if program.Valid() {
		t.Fatal("generated constructor owner must resolve through the tuple type declaration")
	}
}

func TestIndexedProgramAllowsUnmarkedUserConstructorAndStorageConstructor(t *testing.T) {
	program := generatedConstructorTestProgram(t, false)
	program.Types[0].DefaultConstructor = 0
	program.Functions[0].Parameters[0].Type = TypeID(20)
	program.Functions[0].Result = TypeID(20)
	program.Functions[0].Storage = StorageI32
	if !program.Valid() {
		t.Fatal("ordinary user and storage constructors must remain valid without generated provenance")
	}
}

func TestIndexedProgramAllowsUserConstructorOverloadAlongsideGeneratedConstructor(t *testing.T) {
	program := generatedConstructorTestProgram(t, true)
	program.Declarations = append(program.Declarations, Declaration{ID: DeclID(4), Scope: ScopeID(1), Name: "new", Kind: DeclFunction, OwnerType: DeclID(1), Origin: testOrigin()})
	program.Functions = append(program.Functions, Function{ID: FunctionID(4), Declaration: DeclID(4), Result: TypeID(1), Effect: EffectPure, Origin: testOrigin()})
	if !program.Valid() {
		t.Fatal("an ordinary Foo.new overload must remain valid alongside the generated constructor")
	}
}

func generatedConstructorTestProgram(t *testing.T, generated bool) IndexedProgram {
	t.Helper()
	return IndexedProgram{
		Modules: ModuleTable{{ID: ModuleID(1), Name: "main", Files: []FileID{FileID(1)}, Origin: testOrigin()}},
		Types: TypeTable{
			{ID: TypeID(1), Kind: TypeTuple, Elements: []TypeID{TypeID(20)}, DefaultConstructor: DeclID(2), Origin: testOrigin()},
			{ID: TypeID(20), Name: "Int", Kind: TypeNominal, Declaration: DeclID(20), HomeModule: ModuleID(1), Origin: testOrigin()},
		},
		Scopes: ScopeTable{{ID: ScopeID(1), Module: ModuleID(1), Kind: ScopeModule, Entries: []ScopeEntry{{Name: "new", Declaration: DeclID(2)}}, Origin: testOrigin()}},
		Declarations: DeclarationTable{
			{ID: DeclID(1), Scope: ScopeID(1), Name: "Foo", Kind: DeclType, Origin: testOrigin()},
			{ID: DeclID(2), Scope: ScopeID(1), Name: "new", Kind: DeclFunction, OwnerType: DeclID(1), Origin: testOrigin()},
			{ID: DeclID(20), Scope: ScopeID(1), Name: "Int", Kind: DeclType, Origin: testOrigin()},
		},
		Functions: FunctionTable{{ID: FunctionID(3), Declaration: DeclID(2), Parameters: []FunctionParameter{{Type: TypeID(20)}}, Result: TypeID(1), Effect: EffectPure, GeneratedConstructor: generated, Origin: testOrigin()}},
	}
}
