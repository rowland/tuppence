package ir

import "testing"

func TestExplicitImportedTypeConstructor(t *testing.T) {
	p := compileSelectiveImportFixture(t, "alib", `(Local: Count) = import("alib")`)
	addImportedLiteralConstructor(t, &p, 100)
	if !p.Valid() {
		t.Fatal(p.Dump())
	}
	arg := CallArgument{Literal: LiteralInteger, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}
	for _, call := range []CallExpr{{ID: 1, Scope: ScopeID(p.PrimaryModule), Name: "Local", Arguments: []CallArgument{arg}, Origin: p.Modules[1].Origin}, {ID: 2, Scope: ScopeID(p.PrimaryModule), Qualifier: "Local", Name: "new", Arguments: []CallArgument{arg}, Origin: p.Modules[1].Origin}} {
		ids := p.FindCallCandidates(call)
		if len(ids) != 1 || ids[0] != 1<<27 {
			t.Fatalf("imported candidates %v", ids)
		}
		if _, ok := p.ResolveCallPlan(call, ids[0]); !ok {
			t.Fatal("imported plan failed")
		}
	}
}

func TestExplicitTypeConstructorLiteral(t *testing.T) {
	p := IndexedProgram{
		Modules:      ModuleTable{{ID: 1, Name: "main", Files: []FileID{1}, Origin: testOrigin()}},
		SourceFiles:  SourceFileTable{{ID: 1, Path: "test.tup", Module: ModuleFileName{ModuleName: "main"}}},
		Declarations: DeclarationTable{{ID: 20, Scope: 1, Name: "Word", Kind: DeclType, Origin: testOrigin()}, {ID: 21, Scope: 1, Name: "new", Kind: DeclFunction, OwnerType: 20, Origin: testOrigin()}},
		Types:        TypeTable{{ID: 20, Name: "Word", Kind: TypeNominal, Declaration: 20, HomeModule: 1, Origin: testOrigin()}},
		Functions:    FunctionTable{{ID: 1, Declaration: 21, Parameters: []FunctionParameter{{Storage: StorageI8}}, Result: 20, Storage: StorageI8, Effect: EffectPure, Origin: testOrigin()}},
		Scopes:       ScopeTable{{ID: 0x80000001, Module: 1, Kind: ScopeProlog, Origin: testOrigin()}, {ID: 1, Parent: 0x80000001, Module: 1, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Word", Declaration: 20}, {Name: "new", Declaration: 21}}, Origin: testOrigin()}},
	}
	if !p.Valid() {
		t.Fatal("invalid fixture")
	}
	arg := CallArgument{Literal: LiteralInteger, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}
	for _, c := range []CallExpr{{ID: 1, Scope: 1, Name: "Word", Arguments: []CallArgument{arg}, Origin: testOrigin()}, {ID: 2, Scope: 1, Qualifier: "Word", Name: "new", Arguments: []CallArgument{arg}, Origin: testOrigin()}} {
		ids := p.FindCallCandidates(c)
		if len(ids) != 1 || ids[0] != 1 {
			t.Errorf("%s.%s candidates %v", c.Qualifier, c.Name, ids)
			continue
		}
		plan, ok := p.ResolveCallPlan(c, 1)
		if !ok || len(plan.Arguments) != 1 || plan.Arguments[0].Storage != StorageI8 {
			t.Errorf("plan %#v ok %v", plan, ok)
		}
	}
	addNumericDefaultAlias(&p, "Alias", "Word", 30, 20)
	if !p.Valid() {
		t.Fatal("alias fixture invalid")
	}
	for _, call := range []CallExpr{{ID: 4, Scope: 1, Name: "Alias", Arguments: []CallArgument{arg}, Origin: testOrigin()}, {ID: 5, Scope: 1, Qualifier: "Alias", Name: "new", Arguments: []CallArgument{arg}, Origin: testOrigin()}} {
		if ids := p.FindCallCandidates(call); len(ids) != 1 || ids[0] != 1 {
			t.Errorf("alias candidates %v", ids)
		}
		if _, ok := p.ResolveCallPlan(call, 1); !ok {
			t.Error("alias plan failed")
		}
	}
	p.Declarations = append(p.Declarations, Declaration{ID: 22, Scope: 1, Name: "new", Kind: DeclFunction, OwnerType: 20, Origin: testOrigin()})
	p.Functions = append(p.Functions, Function{ID: 2, Declaration: 22, Parameters: []FunctionParameter{{Storage: StorageI64}}, Result: 20, Storage: StorageI64, Effect: EffectPure, Origin: testOrigin()})
	p.Scopes[1].Entries = append(p.Scopes[1].Entries, ScopeEntry{Name: "new", Declaration: 22})
	if !p.Valid() {
		t.Fatal("overload fixture invalid")
	}
	for _, call := range []CallExpr{{ID: 6, Scope: 1, Name: "Alias", Arguments: []CallArgument{arg}, Origin: testOrigin()}, {ID: 7, Scope: 1, Qualifier: "Alias", Name: "new", Arguments: []CallArgument{arg}, Origin: testOrigin()}} {
		ids := p.FindCallCandidates(call)
		if len(ids) != 1 || ids[0] != 1 {
			t.Errorf("overload candidates %v", ids)
		}
	}
	c := CallExpr{ID: 3, Scope: 1, Name: "new", Arguments: []CallArgument{arg}, Origin: testOrigin()}
	if ids := p.FindCallCandidates(c); len(ids) != 0 {
		t.Errorf("leaked: %v", ids)
	}
}
