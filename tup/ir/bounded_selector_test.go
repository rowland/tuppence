package ir

import (
	"slices"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

const boundedSelectorTypes = `Alias = Count
Addable[a] = contract(
 add[a] = fn(a, a) a
 sub[a] = fn(a, a) a
)
`

func TestMixedBoundedSelectorsResolveConcreteSignature(t *testing.T) {
	for _, selectors := range []string{"t: Addable, Alias, Tag, Count", "Alias, t: Addable, Tag, Count"} {
		t.Run(selectors, func(t *testing.T) {
			p, installed, diagnostics := compileBoundedSelectorTest(t, boundedSelectorTypes+
				"pick["+selectors+"] = fn(tag: Tag, n: Count, value: t) Count { n }\n"+
				"add[Token] = fn(x: Token, y: Token) Token { x }\n"+
				"sub = fn(x: Token, y: Token) Token { x }\n"+
				"add[Tag] = fn(x: Tag, y: Tag) Tag { x }\n")
			if !installed || len(diagnostics) != 0 || len(p.Functions) != 4 || !p.Valid() {
				t.Fatalf("expected a valid concrete-result generic and its providers:\n%s", p.Dump())
			}
			f := p.Functions[0]
			if f.Result != 100 || len(f.Parameters) != 3 || f.Parameters[0].Type != 101 || f.Parameters[1].Type != 100 || !slices.Equal(f.GenericParameters, []string{"t"}) {
				t.Fatalf("wrong result-first signature: %+v", f)
			}
			term := f.Parameters[2].Type
			if len(f.Requirements) != 2 {
				t.Fatalf("expected both unused declared operations: %+v", f.Requirements)
			}
			for i, name := range []string{"add", "sub"} {
				if r := f.Requirements[i]; r.Name != name || r.Result != term || !slices.Equal(r.Parameters, []TypeID{term, term}) {
					t.Fatalf("requirement not instantiated on the bounded term: %+v", r)
				}
			}
			call := CallExpr{ID: 1, Scope: 1, Name: "pick", Origin: testOrigin(), Arguments: []CallArgument{{Type: 101}, {Type: 100}, {Type: 102}}}
			got := p.FindCallCandidatesWithResolution(call)
			want := []GenericOperationEvidence{{Candidate: f.ID, Operation: p.Functions[1].ID}, {Candidate: f.ID, Operation: p.Functions[2].ID}}
			if !slices.Equal(got.Functions, []FunctionID{f.ID}) || !slices.Equal(got.OperationEvidence, want) || len(got.RequirementFailures) != 0 || len(got.GenericBindings) != 1 || got.GenericBindings[0].Deferred || !slices.Equal(got.GenericBindings[0].TypeArguments, []TypeID{102}) {
				t.Fatalf("expected a resolved match with both providers: %+v", got)
			}
			call.Arguments[2].Type = 101 // Has add but lacks the unused sub.
			got = p.FindCallCandidatesWithResolution(call)
			if len(got.Functions) != 0 || len(got.OperationEvidence) != 0 || len(got.RequirementFailures) != 1 || got.RequirementFailures[0].Diagnostic.Code != "GENERIC_OPERATION_MISSING" || got.RequirementFailures[0].RequiredAt.Primary != f.Requirements[1].Origin.Primary {
				t.Fatalf("expected the missing unused requirement to reject the call: %+v", got)
			}
		})
	}
}

func TestMixedBoundedSelectorsUseImportLocalNames(t *testing.T) {
	for _, row := range []struct {
		name, localType, selector, result, code string
		want                                    TypeID
	}{
		{name: "renamed type alias", selector: "Renamed", result: "Count", want: 100},
		{name: "hidden type alias name", selector: "Original", result: "Count", code: "TYPE_NOT_FOUND"},
		{name: "renamed nominal", selector: "RenamedTag", result: "CoreTag", want: 101},
		{name: "hidden nominal name", selector: "CoreTag", result: "CoreTag", code: "TYPE_NOT_FOUND"},
		{name: "local type shadows prolog alias", localType: "Renamed = CoreTag\n", selector: "Renamed", result: "CoreTag", want: 101},
		{name: "locally declared original name", localType: "Original = CoreTag\n", selector: "Original", result: "CoreTag", want: 101},
		{name: "qualified exported nominal with binder spelling", selector: "t.Count", result: "Count", want: 100},
		{name: "qualified exported alias bypasses local shadow", localType: "Original = CoreTag\n", selector: "t.Original", result: "Count", want: 100},
		{name: "qualified type mismatch", selector: "t.CoreTag", result: "Count", code: "BOUNDED_SELECTOR_MISMATCH"},
		{name: "private foreign type", selector: "t.Private", result: "Count", code: "TYPE_NOT_FOUND"},
		{name: "missing foreign type", selector: "t.Missing", result: "Count", code: "TYPE_NOT_FOUND"},
		{name: "unbound module name", selector: "zcore.Count", result: "Count", code: "TYPE_NOT_FOUND"},
		{name: "multi-hop qualifier remains unsupported", selector: "t.sub.Count", result: "Count", code: "BOUNDED_SELECTOR_UNSUPPORTED"},
	} {
		t.Run(row.name, func(t *testing.T) {
			p, invalid := BuildIndexedProgram([]string{"main.tup", "zcore.tup"}, CompilationTarget{
				OS: "linux", Architecture: "amd64", PrimaryPath: "main", PrologPaths: []string{"zcore"},
			}, PrologConfig{Enabled: true})
			if len(invalid) != 0 {
				t.Fatalf("invalid module inventory: %v", invalid)
			}
			core := p.Prolog.Modules[0]
			coreScope, _ := p.Scopes.Find(ScopeID(core))
			mainScope, _ := p.Scopes.Find(ScopeID(p.PrimaryModule))
			for i, name := range []string{"Count", "CoreTag", "Original", "Private"} {
				id := DeclID(100 + i)
				p.Declarations = append(p.Declarations, Declaration{ID: id, Scope: coreScope.ID, Kind: DeclType, Name: name, Exported: name != "Private", Origin: coreScope.Origin})
				if name == "Original" {
					p.Aliases = append(p.Aliases, TypeAlias{Declaration: id, Target: 100, Origin: coreScope.Origin})
				} else {
					p.Types = append(p.Types, Type{ID: TypeID(id), Kind: TypeNominal, Declaration: id, Name: name, HomeModule: core, Origin: coreScope.Origin})
				}
			}
			if !p.AddPrologAliases([]ImportAlias{
				{Scope: mainScope.Parent, LocalName: "Count", Module: core, Declaration: 100, Origin: mainScope.Origin},
				{Scope: mainScope.Parent, LocalName: "RenamedTag", Module: core, Declaration: 101, Origin: mainScope.Origin},
				{Scope: mainScope.Parent, LocalName: "Renamed", Module: core, Declaration: 102, Origin: mainScope.Origin},
			}) || !p.Valid() {
				t.Fatalf("invalid prolog fixture:\n%s", p.Dump())
			}
			// Signature lookup intentionally keeps its legacy nominal-name rules.
			if !slices.Equal(p.FindTypeCandidates(mainScope.ID, "CoreTag"), []TypeID{101}) || len(p.FindTypeCandidates(mainScope.ID, "RenamedTag")) != 0 {
				t.Fatal("selector lookup must not change public nominal lookup")
			}
			// Declaring a local alias of a foreign nominal also requires a module import.
			p.Modules[0].Imports = []ImportBinding{{LocalName: "t", Path: "zcore", Target: core, Origin: mainScope.Origin}}
			prefix := boundedSelectorTypes + row.localType + "pick["
			text := prefix + row.selector + ", t: Addable] = fn(n: " + row.result + ", value: t) " + row.result + " { n }\n"
			mod, err := parse.Module(source.NewSource([]byte(text), "main.tup"), ast.NewModule("main"))
			if err != nil {
				t.Fatal(err)
			}
			loaded, report := CompileParsedModuleTypeDeclarations(&p, mod, p.PrimaryModule, mainScope.ID, p.SourceFiles, nextDeclarationID(p.Declarations), nil)
			if !loaded || len(report.Diagnostics) != 0 || !p.Valid() {
				t.Fatalf("invalid selector fixture:\n%s", p.Dump())
			}
			installed, diagnostics := CompileParsedModuleFunctionDeclarations(&p, mod, p.PrimaryModule, mainScope.ID, p.SourceFiles, nextDeclarationID(p.Declarations))
			if row.code == "" {
				if !installed || len(diagnostics) != 0 || len(p.Functions) != 1 || p.Functions[0].Result != row.want || !p.Valid() {
					t.Fatalf("expected selector to match type %d in a valid snapshot:\n%s", row.want, p.Dump())
				}
				return
			}
			wantSpan := Span{File: mainScope.Origin.Primary.File, Start: uint32(len(prefix)), End: uint32(len(prefix) + len(row.selector))}
			if installed || len(diagnostics) != 1 || diagnostics[0].Code != row.code || diagnostics[0].Origin.Primary != wantSpan || len(p.Functions) != 0 || !p.Valid() {
				t.Fatalf("expected %s at selector span %+v with no installation:\n%s", row.code, wantSpan, p.Dump())
			}
		})
	}
}

func TestMixedBoundedSelectorErrorsRejectWholeFunctionBatch(t *testing.T) {
	for _, row := range []struct{ name, declaration, use, code string }{
		{"plain bounded result mismatch", "pick[Count, t: Addable] = fn(x: t, y: t) t { x + y }", "Count", "BOUNDED_SELECTOR_MISMATCH"},
		{"result is not first formal", "pick[Tag, t: Addable, Tag] = fn(tag: Tag, n: Count, value: t) Count { n }", "Tag", "BOUNDED_SELECTOR_MISMATCH"},
		{"first formal is not result", "pick[t: Addable, Alias, Count] = fn(tag: Tag, n: Count, value: t) Count { n }", "Count", "BOUNDED_SELECTOR_MISMATCH"},
		{"concrete selector cannot stand for binder", "pick[Alias, t: Addable, Count, Token] = fn(n: Count, value: t) Count { n }", "Token", "BOUNDED_SELECTOR_MISMATCH"},
		{"unknown name", "pick[Alias, Missing, t: Addable] = fn(n: Count, value: t) Count { n }", "Missing", "TYPE_NOT_FOUND"},
		{"excess selector", "pick[Alias, Count, t: Addable, Tag] = fn(n: Count) Count { n }", "Tag", "BOUNDED_SELECTOR_EXCESS"},
		{"unimported qualifier", "pick[lib.Count, t: Addable] = fn(n: Count, value: t) Count { n }", "lib.Count", "TYPE_NOT_FOUND"},
		{"nilable selector", "pick[?Count, t: Addable] = fn(n: Count, value: t) Count { n }", "?Count", "BOUNDED_SELECTOR_UNSUPPORTED"},
		{"array selector", "pick[Alias, t: Addable, []Tag] = fn(n: Count, value: t) Count { n }", "[]Tag", "BOUNDED_SELECTOR_UNSUPPORTED"},
		{"inferred return", "pick[Alias, t: Addable] = fn(n: Count, value: t) _ { n }", "Alias", "BOUNDED_SELECTOR_UNSUPPORTED"},
		{"no bounded input", "pick[Alias, t: Addable] = fn(n: Count) Count { n }", "", "GENERIC_CONTRACT_BOUND_UNSUPPORTED"},
		{"rest input is not lowered", "pick[Alias, t: Addable] = fn(n: Count, value: t, extra: ...Tag) Count { n }", "", "GENERIC_CONTRACT_BOUND_UNSUPPORTED"},
		{"returns wrong formal", "pick[Alias, t: Addable] = fn(n: Count, value: t) Count { value }", "", "GENERIC_CONTRACT_BODY_UNSUPPORTED"},
		{"returns nonformal", "pick[Alias, t: Addable] = fn(n: Count, value: t) Count { other }", "", "GENERIC_CONTRACT_BODY_UNSUPPORTED"},
		{"effectful body", "pick[Alias, t: Addable] = fx(n: Count, value: t) Count { n }", "", "GENERIC_CONTRACT_BODY_UNSUPPORTED"},
		{"body with statements", "pick[Alias, t: Addable] = fn(n: Count, value: t) Count {\n copy = n\n n\n}", "", "GENERIC_CONTRACT_BODY_UNSUPPORTED"},
	} {
		t.Run(row.name, func(t *testing.T) {
			const prefix = boundedSelectorTypes + "healthy = fn(n: Count) Count { n }\n"
			p, installed, diagnostics := compileBoundedSelectorTest(t, prefix+row.declaration+"\n")
			if installed || len(diagnostics) != 1 || diagnostics[0].Code != row.code || diagnostics[0].Severity != SeverityError || !p.Valid() {
				t.Fatalf("expected %s in a valid snapshot:\n%s", row.code, p.Dump())
			}
			if row.use != "" {
				start := uint32(len(prefix) + strings.Index(row.declaration, row.use))
				want := Span{File: 1, Start: start, End: start + uint32(len(row.use))}
				if got := diagnostics[0].Origin.Primary; got != want {
					t.Errorf("diagnostic span = %+v, want offending selector span %+v", got, want)
				}
			}
			scope, _ := p.Scopes.Find(1)
			if len(p.Functions) != 0 || len(p.Declarations) != 4 || len(scope.Entries) != 1 || len(p.Types) != 3 || len(p.TypeReferences) != 1 {
				t.Fatalf("function batch must leave only the seeded types and alias:\n%s", p.Dump())
			}
		})
	}
}

func TestLocalMixedBoundedSelectorsInstallInLexicalScopes(t *testing.T) {
	const text = boundedSelectorTypes + `outer = fn() _ {
    pick[Alias, t: Addable, Tag] = fn(tag: Tag, n: Count, value: t) Count { n }
    pick = fn(x: Count) Count { x }
    relay = fn() _ {
        pick[u: Addable, Alias, Tag] = fn(tag: Tag, n: Count, value: u) Count { n }
        1
    }
    1
}
sibling = fn() _ {
    marker = fn() _ { 1 }
    1
}
add = fn(x: Token, y: Token) Token { x }
sub = fn(x: Token, y: Token) Token { x }
`
	p, installed, diagnostics := compileBoundedSelectorTestInSecondFile(t, text)
	if !installed || len(diagnostics) != 0 || !p.Valid() || len(p.Functions) != 9 {
		t.Fatalf("expected local signatures in a valid snapshot:\n%s", p.Dump())
	}
	var outerPick, innerPick, relay, marker, outer, sibling Function
	for _, f := range p.Functions {
		decl, _ := p.Declarations.Find(f.Declaration)
		switch decl.Name {
		case "outer":
			outer = f
		case "sibling":
			sibling = f
		case "marker":
			marker = f
		case "relay":
			relay = f
		case "pick":
			if slices.Equal(f.GenericParameters, []string{"t"}) {
				outerPick = f
			} else if slices.Equal(f.GenericParameters, []string{"u"}) {
				innerPick = f
			}
		}
	}
	scopeOf := func(f Function) Scope {
		t.Helper()
		decl, ok := p.Declarations.Find(f.Declaration)
		if !ok {
			t.Fatalf("missing function declaration: %+v", f)
		}
		scope, ok := p.Scopes.Find(decl.Scope)
		if !ok {
			t.Fatalf("missing declaring scope: %+v", decl)
		}
		return scope
	}
	outerBody, relayBody, siblingBody := scopeOf(outerPick), scopeOf(innerPick), scopeOf(marker)
	root := ScopeID(p.PrimaryModule)
	for _, row := range []struct {
		body   Scope
		owner  Function
		parent ScopeID
	}{{outerBody, outer, root}, {relayBody, relay, outerBody.ID}, {siblingBody, sibling, root}} {
		if row.body.Kind != ScopeFunction || row.body.Initial || row.body.Module != p.PrimaryModule || row.body.Parent != row.parent || row.body.Origin.Primary.File != 3 || !row.owner.Origin.Primary.contains(row.body.Origin.Primary) {
			t.Fatalf("wrong body scope for %+v: %+v", row.owner, row.body)
		}
	}
	if outerBody.ID == siblingBody.ID || relayBody.ID == outerBody.ID || relayBody.ID == siblingBody.ID || scopeOf(relay).ID != outerBody.ID {
		t.Fatal("expected separate lexical scopes for separate bodies")
	}
	for _, f := range []Function{outerPick, innerPick} {
		if f.Result != 100 || len(f.Parameters) != 3 || f.Parameters[0].Type != 101 || f.Parameters[1].Type != 100 || len(f.Requirements) != 2 {
			t.Fatalf("wrong mixed-selector signature or bound: %+v", f)
		}
		term := f.Parameters[2].Type
		for i, name := range []string{"add", "sub"} {
			if r := f.Requirements[i]; r.Name != name || r.Result != term || !slices.Equal(r.Parameters, []TypeID{term, term}) {
				t.Fatalf("wrong local contract requirement: %+v", r)
			}
		}
	}
	for _, row := range []struct {
		scope ScopeID
		want  []FunctionID
	}{{outerBody.ID, []FunctionID{outerPick.ID}}, {relayBody.ID, []FunctionID{innerPick.ID}}, {siblingBody.ID, nil}, {root, nil}, {1, nil}} {
		scope, _ := p.Scopes.Find(row.scope)
		call := CallExpr{ID: 1, Scope: row.scope, Name: "pick", Origin: scope.Origin, Arguments: []CallArgument{{Type: 101}, {Type: 100}, {Type: 102}}}
		if got := p.FindCallCandidates(call); !slices.Equal(got, row.want) {
			t.Errorf("scope %d: got candidates %v, want %v", row.scope, got, row.want)
		}
	}
}

func TestLocalMixedBoundedSelectorsRejectWholeFunctionBatch(t *testing.T) {
	const prefix = boundedSelectorTypes + `healthy = fn(x: []Count) Count { 1 }
outer = fn() _ {
    relay = fn() _ {
        pick[Alias, t: Addable, Tag] = fn(tag: Tag, n: Count, value: t) Count { n }
`
	for _, row := range []struct{ declaration, use, code string }{
		{"wrong[Alias, u: Addable, Count] = fn(tag: Tag, n: Count, value: u) Count { n }", "Count]", "BOUNDED_SELECTOR_MISMATCH"},
		{"pick[Alias, u: Addable] = fn(value: u, n: Count) Count { n }", "pick[", "DUPLICATE_GENERIC_FUNCTION"},
	} {
		t.Run(row.code, func(t *testing.T) {
			text := prefix + row.declaration + "\n        1\n    }\n    1\n}\n"
			p, installed, diagnostics := compileBoundedSelectorTestInSecondFile(t, text)
			start := uint32(len(prefix) + strings.Index(row.declaration, row.use))
			want := Span{File: 3, Start: start, End: start + uint32(len(row.use)-1)}
			if installed || len(diagnostics) != 1 || diagnostics[0].Code != row.code || diagnostics[0].Origin.Primary != want || !p.Valid() {
				t.Fatalf("expected %s at %+v in a valid snapshot:\n%s", row.code, want, p.Dump())
			}
			scope, _ := p.Scopes.Find(ScopeID(p.PrimaryModule))
			if len(p.Scopes) != 4 || len(scope.Entries) != 1 || len(p.Functions) != 0 || len(p.Declarations) != 4 || len(p.Types) != 3 || len(p.TypeReferences) != 1 {
				t.Fatalf("rejected function batch published partial state:\n%s", p.Dump())
			}
		})
	}
}

func TestLocalFunctionSignaturesRejectUnmodeledTypeDeclarations(t *testing.T) {
	for _, row := range []struct{ name, body, declaration, typeName string }{
		{"new local type after local function", `    pick[Alias, t: Addable, Tag] = fn(tag: Tag, n: Count, value: t) Count { n }
    Alias = []Tag
`, "Alias = []Tag", "Alias"},
		{"contract in enclosing body", `    Addable[a] = contract(
        sub[a] = fn(a, a) a
    )
    relay = fn() _ {
        pick[Alias, t: Addable, Tag] = fn(tag: Tag, n: Count, value: t) Count { n }
        1
    }
`, "Addable[a]", "Addable"},
	} {
		t.Run(row.name, func(t *testing.T) {
			text := boundedSelectorTypes + "healthy = fn(x: []Count) Count { 1 }\nouter = fn() _ {\n" + row.body + "    1\n}\n"
			start := uint32(strings.LastIndex(text, row.declaration))
			assertRejectedLocalFunctionBatch(t, text, "LOCAL_TYPE_DECLARATION_UNSUPPORTED", start, row.typeName)
		})
	}
}

func TestLocalTypeAliasesResolveSelectorsAndSignaturesLexically(t *testing.T) {
	const text = boundedSelectorTypes + `ModuleTag = Tag
modulePick = fn(x: Count) Count { x }
outer = fn() _ {
    relay = fn() _ {
        pick[Count, t: Addable, Later] = fn(x: Count, value: t) Later { x }
        1
    }
    Count = Later
    Later = ModuleTag
    1
}
sibling = fn() _ {
    siblingPick = fn(x: Count) Count { x }
    1
}
`
	p, installed, diagnostics := compileBoundedSelectorTestInSecondFile(t, text)
	if !installed || len(diagnostics) != 0 || !p.Valid() || len(p.Aliases) != 4 || len(p.Types) != 4 || len(p.Functions) != 6 {
		t.Fatalf("expected just two new aliases and one generic parameter:\n%s", p.Dump())
	}
	for _, alias := range p.Aliases[2:] {
		decl, _ := p.Declarations.Find(alias.Declaration)
		scope, _ := p.Scopes.Find(decl.Scope)
		if alias.Target != 101 || scope.Kind != ScopeFunction || alias.Origin.Primary.File != 3 || decl.Origin.Primary.File != 3 {
			t.Fatalf("wrong local alias declaration or target: %+v: %+v", decl, alias)
		}
	}
	for _, f := range p.Functions {
		decl, _ := p.Declarations.Find(f.Declaration)
		var want TypeID
		switch decl.Name {
		case "pick":
			want = 101
		case "modulePick", "siblingPick":
			want = 100
		default:
			continue
		}
		typ, _ := p.ResolveTypeName(decl.Scope, "Count")
		if f.Result != want || f.Parameters[0].Type != want || typ != want {
			t.Errorf("%s resolved wrong signature or shadowed type: %+v, lookup=%d", decl.Name, f, typ)
		}
		if _, visible := p.ResolveTypeName(decl.Scope, "Later"); visible != (decl.Name == "pick") {
			t.Errorf("%s: unexpected visibility of Later: %v", decl.Name, visible)
		}
	}
}

func TestLocalTypeAliasResolvesPrologBinding(t *testing.T) {
	for _, row := range []struct {
		name, rhs, localName, code string
		explicitImport, reexport   bool
		privateTarget              bool
	}{
		{name: "direct", rhs: "Count", localName: "Count"},
		{name: "forward chain through renamed type alias", rhs: "Later\n    Later = Visible", localName: "Visible", reexport: true},
		{name: "renamed original is hidden", rhs: "Count", localName: "Visible", code: "TYPE_NOT_FOUND"},
		{name: "unselected export is hidden", rhs: "Hidden", localName: "Count", code: "TYPE_NOT_FOUND", explicitImport: true},
		{name: "private name is hidden", rhs: "Private", localName: "Count", code: "TYPE_NOT_FOUND"},
		{name: "foreign private nominal is not a supported alias target", rhs: "Visible", localName: "Visible", reexport: true, privateTarget: true, code: "LOCAL_TYPE_ALIAS_TARGET_UNSUPPORTED"},
	} {
		t.Run(row.name, func(t *testing.T) {
			p, invalid := BuildIndexedProgram([]string{"main.tup", "zcore.tup"}, CompilationTarget{
				OS: "linux", Architecture: "amd64", PrimaryPath: "main", PrologPaths: []string{"zcore"},
			}, PrologConfig{Enabled: true})
			core := p.Prolog.Modules[0]
			coreScope, _ := p.Scopes.Find(ScopeID(core))
			root, _ := p.Scopes.Find(ScopeID(p.PrimaryModule))
			for i, name := range []string{"Count", "Hidden", "Private"} {
				id := DeclID(100 + i)
				p.Declarations = append(p.Declarations, Declaration{ID: id, Scope: coreScope.ID, Kind: DeclType, Name: name, Exported: name != "Private", Origin: coreScope.Origin})
				p.Types = append(p.Types, Type{ID: TypeID(id), Kind: TypeNominal, Declaration: id, Name: name, HomeModule: core, Origin: coreScope.Origin})
			}
			binding := DeclID(100)
			if row.reexport {
				binding = 103
				target := TypeID(100)
				if row.privateTarget {
					target = 102
				}
				p.Declarations = append(p.Declarations, Declaration{ID: binding, Scope: coreScope.ID, Kind: DeclType, Name: "Original", Exported: true, Origin: coreScope.Origin})
				p.Aliases = append(p.Aliases, TypeAlias{Declaration: binding, Target: target, Origin: coreScope.Origin})
			}
			if row.explicitImport {
				p.Modules[0].Imports = []ImportBinding{{LocalName: "core", Path: "zcore", Target: core, Origin: root.Origin}}
			}
			if len(invalid) != 0 || !p.AddPrologAlias(ImportAlias{Scope: root.Parent, LocalName: row.localName, Module: core, Declaration: binding, Origin: root.Origin}) || !p.Valid() {
				t.Fatalf("invalid prolog fixture: %v\n%s", invalid, p.Dump())
			}
			initialAliasCount := len(p.Aliases)
			const prefix = "outer = fn() _ {\n    Local = "
			text := prefix + row.rhs + "\n    pick = fn(x: Local) Local { x }\n    1\n}\n"
			mod, err := parse.Module(source.NewSource([]byte(text), "main.tup"), ast.NewModule("main"))
			if err != nil {
				t.Fatal(err)
			}
			installed, diagnostics := CompileParsedModuleFunctionDeclarations(&p, mod, root.Module, root.ID, p.SourceFiles, nextDeclarationID(p.Declarations))
			if row.code != "" {
				want := Span{File: root.Origin.Primary.File, Start: uint32(len(prefix)), End: uint32(len(prefix) + len(row.rhs))}
				if installed || len(diagnostics) != 1 || diagnostics[0].Code != row.code || diagnostics[0].Origin.Primary != want || len(p.Aliases) != initialAliasCount || len(p.Functions) != 0 || len(p.TypeReferences) != 0 || !p.Valid() {
					t.Fatalf("expected %s at the alias RHS, without installation:\n%s", row.code, p.Dump())
				}
				return
			}
			if !installed || len(diagnostics) != 0 || len(p.Functions) != 2 || !p.Valid() {
				t.Fatalf("expected a valid snapshot with no explicit import:\n%s", p.Dump())
			}
			for _, a := range p.Aliases[initialAliasCount:] {
				if a.Target != 100 {
					t.Fatalf("local alias did not reuse the foreign nominal identity: %+v", a)
				}
			}
			pick := p.Functions[1]
			if len(p.Aliases) == initialAliasCount || pick.Result != 100 || len(pick.Parameters) != 1 || pick.Parameters[0].Type != 100 {
				t.Fatalf("wrong local alias or signature:\n%s", p.Dump())
			}
			if row.reexport {
				forged := p
				forged.TypeReferences = slices.Clone(p.TypeReferences)
				forged.TypeReferences[1].Reference.Name = "Local" // Close the otherwise valid chain.
				if forged.Valid() {
					t.Fatal("accepted a forged cyclic chain of local alias RHS bindings")
				}
				return
			}
			for _, mutation := range []struct {
				name   string
				change func(*IndexedProgram)
			}{
				{"missing RHS reference", func(p *IndexedProgram) { p.TypeReferences = p.TypeReferences[1:] }},
				{"missing prolog binding", func(p *IndexedProgram) { p.ImportAliases = nil }},
				{"wrong lexical spelling", func(p *IndexedProgram) { p.ImportAliases[0].LocalName = "Renamed" }},
				{"wrong canonical identity", func(p *IndexedProgram) { p.ImportAliases[0].Declaration = 101 }},
				{"non-exported target", func(p *IndexedProgram) { p.Declarations[0].Exported = false }},
				{"fake import provenance", func(p *IndexedProgram) { p.ImportAliases[0].Source = ImportAliasSourceUser }},
				{"wrong lexical scope", func(p *IndexedProgram) {
					p.ImportAliases[0].Scope = coreScope.Parent
					p.ImportAliases[0].Origin = coreScope.Origin
				}},
			} {
				t.Run(mutation.name, func(t *testing.T) {
					forged := p
					forged.ImportAliases = slices.Clone(p.ImportAliases)
					forged.Declarations = slices.Clone(p.Declarations)
					mutation.change(&forged)
					if forged.Valid() {
						t.Fatal("accepted forged local alias provenance")
					}
				})
			}
		})
	}
}

func TestLocalTypeAliasRHSUsesModuleAliasOverPrologNominal(t *testing.T) {
	p, invalid := BuildIndexedProgram([]string{"main.tup", "zcore.tup"}, CompilationTarget{
		OS: "linux", Architecture: "amd64", PrimaryPath: "main", PrologPaths: []string{"zcore"},
	}, PrologConfig{Enabled: true})
	if len(invalid) != 0 {
		t.Fatal(invalid)
	}
	root, _ := p.Scopes.Find(ScopeID(p.PrimaryModule))
	core, _ := p.Scopes.Find(ScopeID(p.Prolog.Modules[0]))
	const seed, prologCount TypeID = 100, 101
	p.Declarations = append(p.Declarations,
		Declaration{ID: DeclID(seed), Scope: root.ID, Kind: DeclType, Name: "Seed", Origin: root.Origin},
		Declaration{ID: DeclID(prologCount), Scope: core.ID, Kind: DeclType, Name: "Count", Exported: true, Origin: core.Origin})
	p.Types = append(p.Types,
		Type{ID: seed, Kind: TypeNominal, Declaration: DeclID(seed), Name: "Seed", HomeModule: root.Module, Origin: root.Origin},
		Type{ID: prologCount, Kind: TypeNominal, Declaration: DeclID(prologCount), Name: "Count", HomeModule: core.Module, Origin: core.Origin})
	if !p.AddPrologAlias(ImportAlias{Scope: root.Parent, LocalName: "Count", Module: core.Module, Declaration: DeclID(prologCount), Origin: root.Origin}) {
		t.Fatal("could not install prolog Count")
	}
	const text = "Count = Seed\nouter = fn() _ {\n    Local = Count\n    inner = fn(x: Count) _ { x }\n    1\n}\n"
	mod, err := parse.Module(source.NewSource([]byte(text), "main.tup"), ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	p.compileParsedModules(map[ModuleID]*ast.Module{root.Module: mod})
	if len(p.Diagnostics) != 0 || len(p.Aliases) != 2 || len(p.TypeReferences) != 3 || len(p.Functions) != 2 {
		t.Fatalf("expected both aliases to lower without diagnostics:\n%s", p.Dump())
	}
	local, rhs := p.Aliases[1], p.TypeReferences[1]
	decl, _ := p.Declarations.Find(local.Declaration)
	if decl.Name != "Local" || local.Target != seed || rhs.Reference.Name != "Count" || rhs.Type != seed {
		t.Fatalf("expected Local = Count to reuse main.Seed:\n%s", p.Dump())
	}
	if params := p.Functions[1].Parameters; len(params) != 1 || params[0].Type != seed {
		t.Fatalf("expected the ordinary signature to resolve the nearer module alias:\n%s", p.Dump())
	}
	if !p.Valid() {
		t.Fatalf("lowered snapshot rejected the local alias RHS:\n%s", p.Dump())
	}
	p.Aliases[1].Target = prologCount
	p.TypeReferences[1].Type = prologCount
	if p.Valid() {
		t.Fatal("accepted the shadowed prolog Count as the local alias target")
	}
}

func TestLocalTypeAliasShadowsLegacyContractSelector(t *testing.T) {
	const text = boundedSelectorTypes + `outer = fn() _ {
    pick[Addable] = fn(x: Addable) Addable { x }
    Addable = Tag
    1
}
`
	p, installed, diagnostics := compileBoundedSelectorTest(t, text)
	if !installed || len(diagnostics) != 0 || !p.Valid() || len(p.Functions) != 2 {
		t.Fatalf("expected the local type, not a contract bound:\n%s", p.Dump())
	}
	f := p.Functions[1]
	if f.Generic || f.Result != 101 || f.Parameters[0].Type != 101 {
		t.Fatalf("expected a concrete local signature: %+v", f)
	}
}

func TestLocalTypeAliasesRejectWholeFunctionBatch(t *testing.T) {
	const prefix = boundedSelectorTypes + "healthy = fn(x: []Count) Count { 1 }\nouter = fn() _ {\n"
	for _, row := range []struct{ name, body, code, use, token string }{
		{"missing target", "    pick = fn(x: Local) Local { x }\n    Local = Missing\n", "TYPE_NOT_FOUND", "Missing", "Missing"},
		{"self-cycle shadows the outer type", "    pick = fn(x: Count) Count { x }\n    Count = Count\n", "TYPE_ALIAS_CYCLE", "Count\n", "Count"},
		{"cycle", "    pick = fn(x: Count) Count { x }\n    Count = Later\n    Later = Count\n", "TYPE_ALIAS_CYCLE", "Count\n", "Count"},
		{"selector mismatch", "    pick[Local, t: Addable] = fn(x: Count) Count { x }\n    Local = Tag\n", "BOUNDED_SELECTOR_MISMATCH", "Local,", "Local"},
		{"duplicate alias", "    pick = fn(x: Local) Local { x }\n    Local = Count\n    Local = Tag\n", "DUPLICATE_TYPE_DECLARATION", "Local = Tag", "Local"},
		{"duplicate signature", "    pick = fn(x: Local) Local { x }\n    Local = Count\n    pick = fn(x: Count) Count { x }\n", "DUPLICATE_FUNCTION_SIGNATURE", "pick = fn(x: Count)", "pick"},
		{"shadowed explicit bound", "    pick[t: Addable] = fn(x: t) t { x }\n    Addable = Tag\n", "GENERIC_CONTRACT_BOUND_UNSUPPORTED", "Addable]", "Addable"},
		{"multi-hop qualified alias RHS", "    pick = fn(x: Count) Count { x }\n    Local = m.sub.Tag\n", "LOCAL_TYPE_DECLARATION_UNSUPPORTED", "Local =", "Local"},
		{"parameterized alias", "    pick = fn(x: Count) Count { x }\n    Local[a] = Tag\n", "LOCAL_TYPE_DECLARATION_UNSUPPORTED", "Local[a]", "Local"},
	} {
		t.Run(row.name, func(t *testing.T) {
			text := prefix + row.body + "    1\n}\n"
			start := uint32(strings.LastIndex(text, row.use))
			assertRejectedLocalFunctionBatch(t, text, row.code, start, row.token)
		})
	}
}

func TestLocalTypeAliasDoesNotRebindModuleContractField(t *testing.T) {
	const text = boundedSelectorTypes + `HasCount = contract(
    id: Count
)
outer = fn() _ {
    get[HasCount] = fn(v: HasCount) BaseCount { return v.id }
    Count = Tag
    BaseCount = Alias
    1
}
`
	p, installed, diagnostics := compileBoundedSelectorTest(t, text)
	if !installed || len(diagnostics) != 0 || !p.Valid() || len(p.Functions) != 2 {
		t.Fatalf("expected the module contract to retain its own Count binding:\n%s", p.Dump())
	}
	f := p.Functions[1]
	if f.Result != 100 || len(f.FieldRequirements) != 1 || f.FieldRequirements[0].Result != 100 {
		t.Fatalf("wrong field-bound signature: %+v", f)
	}
}

func TestLocalTypeAliasRejectsStructuredTarget(t *testing.T) {
	const text = `Row = type (id: Tag)
outer = fn() _ {
    pick = fn(x: Local) Local { x }
    Local = Row
    1
}
`
	p, installed, diagnostics := compileBoundedSelectorTest(t, text)
	if installed || len(diagnostics) != 1 || diagnostics[0].Code != "LOCAL_TYPE_ALIAS_TARGET_UNSUPPORTED" ||
		len(p.Functions) != 1 || len(p.Aliases) != 1 || !p.Valid() {
		t.Fatalf("expected structured target rejection without installing local records:\n%s", p.Dump())
	}
}

func TestLocalFunctionSignaturesRejectDuplicateParameterTypes(t *testing.T) {
	const text = boundedSelectorTypes + `healthy = fn(x: []Count) Count { 1 }
outer = fn() _ {
    pick = fn(x: Count) Count { x }
    pick = fn(y: Count) Tag { 1 }
    1
}
`
	start := uint32(strings.LastIndex(text, "pick ="))
	assertRejectedLocalFunctionBatch(t, text, "DUPLICATE_FUNCTION_SIGNATURE", start, "pick")
}

func TestLocalFunctionSignaturesRejectDuplicateGeneratedTypes(t *testing.T) {
	for _, row := range []struct{ name, first, second string }{
		{"any", "any", "any"},
		{"array", "[2]Count", "[2]Count"},
	} {
		t.Run(row.name, func(t *testing.T) {
			text := boundedSelectorTypes + "healthy = fn(x: []Count) Count { 1 }\nouter = fn() _ {\n" +
				"    pick = fn(x: " + row.first + ") _ { 1 }\n" +
				"    pick = fn(y: " + row.second + ") _ { 2 }\n    1\n}\n"
			start := uint32(strings.LastIndex(text, "pick ="))
			assertRejectedLocalFunctionBatch(t, text, "DUPLICATE_FUNCTION_SIGNATURE", start, "pick")
		})
	}
}

func TestLocalFunctionSignaturesAcceptDistinctGeneratedShapes(t *testing.T) {
	for _, row := range []struct{ name, first, second string }{
		{"array length", "[2]Count", "[3]Count"},
		{"fixed zero versus dynamic array", "[0]Count", "[]Count"},
		{"array element", "[]Count", "[]Tag"},
	} {
		t.Run(row.name, func(t *testing.T) {
			text := boundedSelectorTypes + "outer = fn() _ {\n" +
				"    pick = fn(x: " + row.first + ") _ { 1 }\n" +
				"    pick = fn(y: " + row.second + ") _ { 2 }\n    1\n}\n"
			p, installed, diagnostics := compileBoundedSelectorTest(t, text)
			if !installed || len(diagnostics) != 0 || len(p.Functions) != 3 || !p.Valid() {
				t.Fatalf("expected distinct local overloads:\n%s", p.Dump())
			}
		})
	}
}

func TestLocalFunctionSignaturesKeepUnrelatedScopesIndependent(t *testing.T) {
	const text = boundedSelectorTypes + `pick = fn(x: Count) Count { x }
outer = fn() _ {
    pick[Count] = fn(x: Count) Count { x }
    pick[Tag] = fn(x: Tag) Tag { x }
    sibling = fn() _ {
        Alias = Tag
        1
    }
    relay = fn() _ {
        pick = fn(x: Count) Count { x }
        1
    }
    1
}
`
	p, installed, diagnostics := compileBoundedSelectorTestInSecondFile(t, text)
	if !installed || len(diagnostics) != 0 || len(p.Functions) != 7 || !p.Valid() {
		t.Fatalf("expected independent lexical scopes and distinct overloads:\n%s", p.Dump())
	}
}

func assertRejectedLocalFunctionBatch(t *testing.T, text, code string, start uint32, name string) {
	t.Helper()
	p, installed, diagnostics := compileBoundedSelectorTestInSecondFile(t, text)
	want := Span{File: 3, Start: start, End: start + uint32(len(name))}
	if installed || len(diagnostics) != 1 || diagnostics[0].Severity != SeverityError || diagnostics[0].Code != code || diagnostics[0].Origin.Primary != want || !p.Valid() {
		t.Fatalf("expected %s at %+v in a valid snapshot:\n%s", code, want, p.Dump())
	}
	scope, _ := p.Scopes.Find(ScopeID(p.PrimaryModule))
	if len(p.Diagnostics) != 1 || len(p.Scopes) != 4 || len(scope.Entries) != 1 || len(p.Functions) != 0 || len(p.Declarations) != 4 || len(p.Types) != 3 || len(p.TypeReferences) != 1 || len(p.Aliases) != 1 {
		t.Fatalf("rejected function batch published partial state:\n%s", p.Dump())
	}
}

func compileBoundedSelectorTest(t *testing.T, text string) (IndexedProgram, bool, []Diagnostic) {
	t.Helper()
	return compileBoundedSelectorTestFiles(t, text, []string{"main.tup"})
}

func compileBoundedSelectorTestInSecondFile(t *testing.T, text string) (IndexedProgram, bool, []Diagnostic) {
	t.Helper()
	return compileBoundedSelectorTestFiles(t, text, []string{"aaa.tup", "main-a.tup", "main-b.tup"})
}

func compileBoundedSelectorTestFiles(t *testing.T, text string, paths []string) (IndexedProgram, bool, []Diagnostic) {
	t.Helper()
	mod, err := parse.Module(source.NewSource([]byte(text), paths[len(paths)-1]), ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	p, invalid := BuildIndexedProgram(paths, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}, PrologConfig{})
	root, _ := p.Scopes.Find(ScopeID(p.PrimaryModule))
	for i, name := range []string{"Count", "Tag", "Token"} {
		id := DeclID(100 + i)
		p.Declarations = append(p.Declarations, Declaration{ID: id, Scope: root.ID, Kind: DeclType, Name: name, Origin: root.Origin})
		p.Types = append(p.Types, Type{ID: TypeID(id), Kind: TypeNominal, Declaration: id, Name: name, HomeModule: root.Module, Origin: root.Origin})
	}
	// Give the alias collector a module-owned fallback for unstamped RHS nodes.
	moduleFiles := slices.DeleteFunc(slices.Clone(p.SourceFiles), func(file SourceFile) bool {
		return !moduleOwnsOrigin(p.Modules, root.Module, Origin{Primary: Span{File: file.ID}})
	})
	loaded, report := CompileParsedModuleTypeDeclarations(&p, mod, root.Module, root.ID, moduleFiles, nextDeclarationID(p.Declarations), nil)
	if len(invalid) != 0 || !loaded || len(report.Diagnostics) != 0 || !p.Valid() {
		t.Fatalf("invalid selector fixture:\n%s", p.Dump())
	}
	installed, diagnostics := CompileParsedModuleFunctionDeclarations(&p, mod, root.Module, root.ID, p.SourceFiles, nextDeclarationID(p.Declarations))
	return p, installed, diagnostics
}
