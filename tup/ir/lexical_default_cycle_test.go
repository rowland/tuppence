package ir

import "testing"

func TestSelectiveDefaultRejectsForgedExportAlias(t *testing.T) {
	p := compileSelectiveImportFixture(t, "alib", "(Int: Count) = import(\"alib\")\n")
	if id, ok := p.defaultLiteralType(ScopeID(p.PrimaryModule), CallArgument{Literal: LiteralInteger}); !ok || id != 100 {
		t.Fatalf("valid selective alias: %d %t; %s", id, ok, p.Dump())
	}
	for i := range p.TypeReferences {
		if p.TypeReferences[i].Reference.ID == TypeReferenceID(p.ImportAliases[0].Declaration) {
			p.TypeReferences[i].Reference.Name = "Missing"
		}
	}
	if id, ok := p.defaultLiteralType(ScopeID(p.PrimaryModule), CallArgument{Literal: LiteralInteger}); ok {
		t.Fatalf("forged selected alias resolved %d", id)
	}
	if id, ok := p.ResolveTypeName(ScopeID(p.PrimaryModule), "Int"); ok {
		t.Fatalf("ordinary lookup resolved forged selected alias %d", id)
	}
}

func TestDefaultLiteralTypeRejectsInvalidDownstreamAlias(t *testing.T) {
	o := Origin{Primary: Span{File: 1, Start: 10, End: 20}}
	r := Origin{Primary: Span{File: 1, Start: 15, End: 20}}
	p := IndexedProgram{
		Scopes:         ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Initial: true}, {ID: 2, Parent: 1, Module: 1, Kind: ScopeFunction, Entries: []ScopeEntry{{Name: "Int", Declaration: 2}, {Name: "Other", Declaration: 3}}}},
		Declarations:   DeclarationTable{{ID: 1, Scope: 1, Name: "Word", Kind: DeclType, Origin: o}, {ID: 2, Scope: 2, Name: "Int", Kind: DeclType, Origin: o}, {ID: 3, Scope: 2, Name: "Other", Kind: DeclType, Origin: o}},
		Types:          TypeTable{{ID: 1, Name: "Word", Kind: TypeNominal, Declaration: 1, HomeModule: 1, Origin: o}},
		Aliases:        TypeAliasTable{{Declaration: 2, Target: 1, Origin: r}, {Declaration: 3, Target: 1, Origin: r}},
		TypeReferences: []ResolvedTypeReference{{Reference: TypeReference{ID: 2, Scope: 2, Name: "Other", Origin: r}, Type: 1}},
	}
	if id, ok := p.defaultLiteralType(2, CallArgument{Literal: LiteralInteger}); ok {
		t.Fatalf("invalid downstream alias resolved %d", id)
	}
}

func TestModuleDefaultAliasCanReferencePrologType(t *testing.T) {
	o := Origin{Primary: Span{File: 1, Start: 10, End: 20}}
	r := Origin{Primary: Span{File: 1, Start: 15, End: 20}}
	providerOrigin := Origin{Primary: Span{File: 2, Start: 1, End: 5}}
	p := IndexedProgram{
		Modules:        ModuleTable{{ID: 1, Name: "main", Files: []FileID{1}, Origin: testOrigin()}, {ID: 2, Name: "core", Files: []FileID{2}, Origin: providerOrigin}},
		Prolog:         PrologConfig{Enabled: true, Modules: []ModuleID{2}, Architecture: "amd64"},
		Scopes:         ScopeTable{{ID: 3, Module: 1, Kind: ScopeProlog}, {ID: 1, Module: 1, Parent: 3, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Int", Declaration: 2}}}, {ID: 2, Module: 2, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Word", Declaration: 1}}}},
		Declarations:   DeclarationTable{{ID: 1, Scope: 2, Name: "Word", Kind: DeclType, Exported: true, Origin: providerOrigin}, {ID: 2, Scope: 1, Name: "Int", Kind: DeclType, Origin: o}},
		Types:          TypeTable{{ID: 1, Name: "Word", Kind: TypeNominal, Declaration: 1, HomeModule: 2, Origin: providerOrigin}},
		Aliases:        TypeAliasTable{{Declaration: 2, Target: 1, Origin: r}},
		TypeReferences: []ResolvedTypeReference{{Reference: TypeReference{ID: 2, Scope: 1, Name: "Word", Origin: r}, Type: 1}},
		ImportAliases:  ImportAliasTable{{Scope: 3, LocalName: "Word", Module: 2, Declaration: 1, Source: ImportAliasSourceProlog, Origin: testOrigin()}},
	}
	if id, ok := p.defaultLiteralType(1, CallArgument{Literal: LiteralInteger}); !ok || id != 1 {
		t.Fatalf("prolog-backed module alias: %d %t", id, ok)
	}
}

func TestDefaultLiteralTypePrologExportedAlias(t *testing.T) {
	o := Origin{Primary: Span{File: 2, Start: 10, End: 20}}
	r := Origin{Primary: Span{File: 2, Start: 15, End: 20}}
	p := IndexedProgram{
		Modules:        ModuleTable{{ID: 1, Name: "main", Files: []FileID{1}, Origin: testOrigin()}, {ID: 2, Name: "core", Files: []FileID{2}, Origin: o}},
		Prolog:         PrologConfig{Enabled: true, Modules: []ModuleID{2}, Architecture: "amd64"},
		Scopes:         ScopeTable{{ID: 3, Module: 1, Kind: ScopeProlog}, {ID: 1, Module: 1, Parent: 3, Kind: ScopeModule, Initial: true}, {ID: 2, Module: 2, Kind: ScopeModule, Initial: true, Entries: []ScopeEntry{{Name: "Word", Declaration: 1}, {Name: "Int", Declaration: 2}}}},
		Declarations:   DeclarationTable{{ID: 1, Scope: 2, Name: "Word", Kind: DeclType, Origin: o}, {ID: 2, Scope: 2, Name: "Int", Kind: DeclType, Exported: true, Origin: o}},
		Types:          TypeTable{{ID: 1, Name: "Word", Kind: TypeNominal, Declaration: 1, HomeModule: 2, Origin: o}},
		Aliases:        TypeAliasTable{{Declaration: 2, Target: 1, Origin: r}},
		TypeReferences: []ResolvedTypeReference{{Reference: TypeReference{ID: 2, Scope: 2, Name: "Word", Origin: r}, Type: 1}},
		ImportAliases:  ImportAliasTable{{Scope: 3, LocalName: "Int", Module: 2, Declaration: 2, Source: ImportAliasSourceProlog, Origin: testOrigin()}},
	}
	if id, ok := p.defaultLiteralType(1, CallArgument{Literal: LiteralInteger}); !ok || id != 1 {
		t.Fatalf("exported prolog alias: %d %t", id, ok)
	}
	if id, ok := p.ResolveTypeName(1, "Int"); !ok || id != 1 {
		t.Fatalf("ordinary lookup of exported prolog alias: %d %t", id, ok)
	}
	p.TypeReferences[0].Reference.Name = "Missing"
	if id, ok := p.defaultLiteralType(1, CallArgument{Literal: LiteralInteger}); ok {
		t.Fatalf("forged alias resolved %d", id)
	}
}

func TestDefaultLiteralTypeRejectsCyclicLocalAliases(t *testing.T) {
	o := Origin{Primary: Span{File: 1, Start: 10, End: 30}}
	r1 := Origin{Primary: Span{File: 1, Start: 15, End: 30}}
	r2 := Origin{Primary: Span{File: 1, Start: 20, End: 30}}
	p := IndexedProgram{Scopes: ScopeTable{{ID: 2, Module: 1, Kind: ScopeFunction, Entries: []ScopeEntry{{Name: "Int", Declaration: 2}, {Name: "Other", Declaration: 3}}}}, Declarations: DeclarationTable{{ID: 2, Scope: 2, Name: "Int", Kind: DeclType, Origin: o}, {ID: 3, Scope: 2, Name: "Other", Kind: DeclType, Origin: o}}, Types: TypeTable{{ID: 1, Name: "Word", Kind: TypeNominal, Declaration: 1, HomeModule: 1, Origin: o}}, Aliases: TypeAliasTable{{Declaration: 2, Target: 1, Origin: r1}, {Declaration: 3, Target: 1, Origin: r2}}, TypeReferences: []ResolvedTypeReference{{Reference: TypeReference{ID: 2, Scope: 2, Name: "Other", Origin: r1}, Type: 1}, {Reference: TypeReference{ID: 3, Scope: 2, Name: "Int", Origin: r2}, Type: 1}}}
	if _, ok := p.defaultLiteralType(2, CallArgument{Literal: LiteralInteger}); ok {
		t.Fatal("cyclic local aliases resolved a default")
	}
}

func TestDefaultLiteralTypeRejectsCyclicScopeWithAliasBinding(t *testing.T) {
	o := Origin{Primary: Span{File: 1, Start: 10, End: 20}}
	r := Origin{Primary: Span{File: 1, Start: 15, End: 20}}
	p := IndexedProgram{Scopes: ScopeTable{{ID: 2, Parent: 2, Module: 1, Kind: ScopeFunction, Entries: []ScopeEntry{{Name: "Int", Declaration: 2}}}}, Declarations: DeclarationTable{{ID: 2, Scope: 2, Name: "Int", Kind: DeclType, Origin: o}}, Types: TypeTable{{ID: 1, Name: "Word", Kind: TypeNominal, Declaration: 1, HomeModule: 1, Origin: o}}, Aliases: TypeAliasTable{{Declaration: 2, Target: 1, Origin: r}}, TypeReferences: []ResolvedTypeReference{{Reference: TypeReference{ID: 2, Scope: 2, Name: "Missing", Origin: r}, Type: 1}}}
	if _, ok := p.defaultLiteralType(2, CallArgument{Literal: LiteralInteger}); ok {
		t.Fatal("cyclic scope resolved a default")
	}
}

func TestResolveTypeNameRejectsAmbiguousLocalBindings(t *testing.T) {
	p := IndexedProgram{
		Scopes:       ScopeTable{{ID: 2, Kind: ScopeFunction, Entries: []ScopeEntry{{Name: "Int", Declaration: 2}, {Name: "Int", Declaration: 3}}}},
		Declarations: DeclarationTable{{ID: 2, Scope: 2, Name: "Int", Kind: DeclType}, {ID: 3, Scope: 2, Name: "Int", Kind: DeclType}},
		Aliases:      TypeAliasTable{{Declaration: 2, Target: 1}, {Declaration: 3, Target: 1}},
	}
	if id, ok := p.ResolveTypeName(2, "Int"); ok {
		t.Fatalf("ambiguous local bindings resolved type %d", id)
	}
}

func TestResolveTypeNameRejectsCyclicScopeWithAliasBinding(t *testing.T) {
	o := Origin{Primary: Span{File: 1, Start: 10, End: 20}}
	r := Origin{Primary: Span{File: 1, Start: 15, End: 20}}
	p := IndexedProgram{Scopes: ScopeTable{{ID: 2, Parent: 2, Module: 1, Kind: ScopeFunction}}, Declarations: DeclarationTable{{ID: 2, Scope: 1, Name: "Int", Kind: DeclType, Origin: o}}, ImportAliases: ImportAliasTable{{Scope: 2, LocalName: "Int", Declaration: 2, Module: 1, Origin: r}}}
	if _, ok := p.ResolveTypeName(2, "Int"); ok {
		t.Fatal("cyclic scope resolved a type")
	}
}

func TestDefaultLiteralTypeRejectsScopeParentCycle(t *testing.T) {
	p := IndexedProgram{Scopes: ScopeTable{{ID: 1, Parent: 2}, {ID: 2, Parent: 1}}}
	if _, ok := p.defaultLiteralType(1, CallArgument{Literal: LiteralInteger}); ok {
		t.Fatal("cyclic scopes must not resolve a default")
	}
}
