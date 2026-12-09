package ir

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
	"testing"
)

func TestSameBatchNamedImportAliasDependency(t *testing.T) {
	for _, text := range []string{
		"lib = import(\"alib\")\nInt = Extra\nExtra = lib.Count\n",
		"lib = import(\"alib\")\nExtra = lib.Count\nInt = Extra\n",
	} {
		t.Run(text, func(t *testing.T) {
			p := compileSelectiveImportFixture(t, "alib", text)
			if len(p.Diagnostics) != 0 || !p.Valid() {
				t.Fatalf("batch should resolve: %s", p.Dump())
			}
			scope := ScopeID(p.PrimaryModule)
			if id, ok := p.ResolveTypeName(scope, "Int"); !ok || id != 100 {
				t.Fatalf("Int=%d,%t", id, ok)
			}
			var found bool
			for _, ref := range p.TypeReferences {
				if ref.Reference.Scope == scope && ref.Reference.Name == "Count" && ref.Qualifier == "lib" && ref.Type == 100 {
					found = true
				}
			}
			if !found {
				t.Fatalf("missing named import provenance: %s", p.Dump())
			}
		})
	}
}

func TestNamedImportAliasRejectsForgedQualifier(t *testing.T) {
	p := compileSelectiveImportFixture(t, "alib", "lib = import(\"alib\")\nInt = lib.Count\n")
	scope := ScopeID(p.PrimaryModule)
	if !p.Valid() {
		t.Fatalf("invalid fixture: %s", p.Dump())
	}
	if id, ok := p.ResolveTypeName(scope, "Int"); !ok || id != 100 {
		t.Fatalf("valid alias: %d,%t", id, ok)
	}
	p.TypeReferences = append([]ResolvedTypeReference(nil), p.TypeReferences...)
	found := false
	for i := range p.TypeReferences {
		ref := &p.TypeReferences[i]
		if ref.Reference.Scope == scope && ref.Reference.Name == "Count" && ref.Qualifier == "lib" {
			ref.Qualifier = "fake"
			found = true
		}
	}
	if !found {
		t.Fatal("missing named import RHS")
	}
	if p.Valid() {
		t.Fatal("forged qualifier must invalidate program")
	}
	if _, ok := p.defaultLiteralType(scope, CallArgument{Literal: LiteralInteger}); ok {
		t.Fatal("forged qualifier must not resolve default")
	}
	if id, ok := p.ResolveTypeName(scope, "Int"); ok {
		t.Fatalf("forged qualifier resolved ordinary lookup to %d", id)
	}
}

func TestSameBatchStructuredAliasDependency(t *testing.T) {
	for _, text := range []string{"Thing = type()\nAlias = Thing\n", "Alias = Thing\nThing = type()\n"} {
		t.Run(text, func(t *testing.T) {
			p := compileSelectiveImportFixture(t, "alib", text)
			if len(p.Diagnostics) != 0 || !p.Valid() {
				t.Fatalf("batch should resolve: %s", p.Dump())
			}
			scope := ScopeID(p.PrimaryModule)
			thing, ok := p.ResolveTypeName(scope, "Thing")
			alias, aliasOK := p.ResolveTypeName(scope, "Alias")
			if !ok || !aliasOK || thing != alias {
				t.Fatalf("Thing=%d,%t Alias=%d,%t", thing, ok, alias, aliasOK)
			}
		})
	}
}

func TestSameBatchAliasDependencyRollback(t *testing.T) {
	for _, text := range []string{
		"lib = import(\"alib\")\nInt = Extra\nExtra = lib.Missing\n",
		"lib = import(\"alib\")\nExtra = lib.Missing\nInt = Extra\n",
		"Thing = type()\nAlias = Thing\nBad = Missing\n",
		"Bad = Missing\nAlias = Thing\nThing = type()\n",
	} {
		t.Run(text, func(t *testing.T) {
			p := compileSelectiveImportFixture(t, "alib", text)
			if len(p.Diagnostics) == 0 || !p.Valid() {
				t.Fatalf("expected valid rollback with diagnostics: %s", p.Dump())
			}
			scope := ScopeID(p.PrimaryModule)
			for _, decl := range p.Declarations {
				if decl.Scope == scope {
					t.Fatalf("declaration survived rollback: %#v", decl)
				}
			}
			for _, ref := range p.TypeReferences {
				if ref.Reference.Scope == scope {
					t.Fatalf("reference survived rollback: %#v", ref)
				}
			}
		})
	}
}

func TestSameBatchImportedAliasDependency(t *testing.T) {
	for _, text := range []string{
		"Int = Extra\nExtra = import(\"alib\").Count\n",
		"Extra = import(\"alib\").Count\nInt = Extra\n",
	} {
		t.Run(text, func(t *testing.T) {
			p := compileSelectiveImportFixture(t, "alib", text)
			if len(p.Diagnostics) != 0 || !p.Valid() {
				t.Fatalf("batch should resolve: %s", p.Dump())
			}
			scope := ScopeID(p.PrimaryModule)
			ordinary, ok := p.ResolveTypeName(scope, "Int")
			literal, literalOK := p.defaultLiteralType(scope, CallArgument{Literal: LiteralInteger})
			if !ok || !literalOK || ordinary != 100 || literal != ordinary {
				t.Fatalf("ordinary=%d,%t literal=%d,%t: %s", ordinary, ok, literal, literalOK, p.Dump())
			}
			var local, imported bool
			for _, ref := range p.TypeReferences {
				if ref.Reference.Scope != scope {
					continue
				}
				if ref.Reference.Name == "Extra" && ref.Type == 100 && ref.ImportPath == "" && ref.ImportModule == 0 {
					local = true
				}
				if ref.Reference.Name == "Count" && ref.Type == 100 && ref.ImportPath == "alib" && ref.ImportModule.Valid() {
					imported = true
				}
			}
			if !local || !imported {
				t.Fatalf("missing RHS provenance: %s", p.Dump())
			}
			forged := p
			forged.TypeReferences = append([]ResolvedTypeReference(nil), p.TypeReferences...)
			for i := range forged.TypeReferences {
				if forged.TypeReferences[i].Reference.Scope == scope && forged.TypeReferences[i].Reference.Name == "Count" {
					forged.TypeReferences[i].ImportPath = "missing"
				}
			}
			if forged.Valid() {
				t.Fatal("stale import provenance must invalidate the batch")
			}
			if _, ok := forged.defaultLiteralType(scope, CallArgument{Literal: LiteralInteger}); ok {
				t.Fatal("stale import provenance must not resolve the default")
			}
		})
	}
}

func TestImportedAliasDependencyRollback(t *testing.T) {
	for _, text := range []string{
		"Int = Extra\nExtra = import(\"alib\").Missing\n",
		"Extra = import(\"alib\").Missing\nInt = Extra\n",
	} {
		t.Run(text, func(t *testing.T) {
			p := compileSelectiveImportFixture(t, "alib", text)
			if len(p.Diagnostics) == 0 {
				t.Fatal("expected import failure")
			}
			scope := ScopeID(p.PrimaryModule)
			for _, name := range []string{"Int", "Extra"} {
				if _, ok := p.ResolveTypeName(scope, name); ok {
					t.Fatalf("%s survived failed batch", name)
				}
			}
			for _, decl := range p.Declarations {
				if decl.Scope == scope {
					t.Fatalf("declaration survived failed batch: %#v", decl)
				}
			}
			for _, ref := range p.TypeReferences {
				if ref.Reference.Scope == scope {
					t.Fatalf("reference survived failed batch: %#v", ref)
				}
			}
		})
	}
}

func TestMixedImportAndSameBatchAliases(t *testing.T) {
	p := compileSelectiveImportFixture(t, "alib", "Int = Other\nOther = Word\nExtra = import(\"alib\").Count\n", func(p *IndexedProgram) {
		main, _ := p.Modules.Find(p.PrimaryModule)
		p.Declarations = append(p.Declarations, Declaration{ID: 200, Scope: ScopeID(main.ID), Name: "Word", Kind: DeclType, Origin: main.Origin})
		p.Types = append(p.Types, Type{ID: 200, Name: "Word", Kind: TypeNominal, Declaration: 200, HomeModule: main.ID, Origin: main.Origin})
		for i := range p.Scopes {
			if p.Scopes[i].ID == ScopeID(main.ID) {
				p.Scopes[i].Entries = append(p.Scopes[i].Entries, ScopeEntry{Name: "Word", Declaration: 200})
			}
		}
	})
	if len(p.Diagnostics) != 0 {
		t.Fatalf("mixed batch failed: %s", p.Dump())
	}
	if id, ok := p.defaultLiteralType(ScopeID(p.PrimaryModule), CallArgument{Literal: LiteralInteger}); !ok || id != 200 {
		t.Fatalf("same-batch alias resolved %d %t: %s", id, ok, p.Dump())
	}
}

func TestModuleAliasChainNumericDefault(t *testing.T) {
	src := source.NewSource([]byte("Foo = type(value: 0)\nInt = Other\nOther = Word"), "test.tup")
	module, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	var declarations []*ast.TypeDeclaration
	for _, item := range module.TopLevelItems {
		if d, ok := item.(*ast.TypeDeclaration); ok {
			declarations = append(declarations, d)
		}
	}
	p := IndexedProgram{
		Modules:         ModuleTable{{ID: 1, Name: "main", Files: []FileID{1}, Origin: testOrigin()}},
		SourceFiles:     SourceFileTable{{ID: 1, Path: "test.tup", Module: ModuleFileName{ModuleName: "main"}}},
		Declarations:    DeclarationTable{{ID: 20, Scope: 1, Name: "Word", Kind: DeclType, Origin: testOrigin()}, {ID: 21, Scope: 1, Name: "new", Kind: DeclFunction, OwnerType: 20, Origin: testOrigin()}},
		Types:           TypeTable{{ID: 20, Name: "Word", Kind: TypeNominal, Declaration: 20, HomeModule: 1, Origin: testOrigin()}},
		Functions:       FunctionTable{{ID: 1, Declaration: 21, Parameters: []FunctionParameter{{Storage: StorageI8}}, Result: 20, Storage: StorageI8, Effect: EffectPure, Origin: testOrigin()}},
		Scopes:          ScopeTable{{ID: 0x80000001, Module: 1, Kind: ScopeProlog, Origin: testOrigin()}, {ID: 1, Parent: 0x80000001, Module: 1, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Word", Declaration: 20}}, Origin: testOrigin()}},
		LiteralDefaults: LiteralDefaults{Int: 20, IntConstructor: 1},
	}
	if !p.InstallCollectedTypeDeclarations(1, CollectTypeDeclarations(1, 1, 1, 10, declarations)) {
		t.Fatalf("installation failed: %#v", p.Diagnostics)
	}
	foo, ok := p.Types.Find(11)
	if !ok || len(foo.Elements) != 1 || foo.Elements[0] != 20 {
		t.Fatalf("wrong default: %#v", foo)
	}
	if !p.Valid() {
		t.Fatalf("invalid program: %s", p.Dump())
	}
	ordinary, ordinaryOK := p.ResolveTypeName(1, "Int")
	literal, literalOK := p.defaultLiteralType(1, CallArgument{Literal: LiteralInteger})
	if !ordinaryOK || !literalOK || ordinary != 20 || ordinary != literal {
		t.Fatalf("ordinary and literal resolution disagree: ordinary=%d,%t literal=%d,%t", ordinary, ordinaryOK, literal, literalOK)
	}
	forged := p
	forged.TypeReferences = append([]ResolvedTypeReference(nil), p.TypeReferences...)
	for i := range forged.TypeReferences {
		if forged.TypeReferences[i].Reference.Name == "Other" {
			forged.TypeReferences = append(forged.TypeReferences[:i], forged.TypeReferences[i+1:]...)
			break
		}
	}
	if _, ok := forged.defaultLiteralType(1, CallArgument{Literal: LiteralInteger}); ok {
		t.Fatal("missing module alias RHS must not resolve a numeric default")
	}
	cyclic := p
	cyclic.TypeReferences = append([]ResolvedTypeReference(nil), p.TypeReferences...)
	for i := range cyclic.TypeReferences {
		if cyclic.TypeReferences[i].Reference.Name == "Word" {
			cyclic.TypeReferences[i].Reference.Name = "Int"
		}
	}
	if _, ok := cyclic.defaultLiteralType(1, CallArgument{Literal: LiteralInteger}); ok {
		t.Fatal("cyclic module aliases must not resolve a numeric default")
	}
}
