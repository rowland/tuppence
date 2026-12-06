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
				"add = fn(x: Token, y: Token) Token { x }\n"+
				"sub = fn(x: Token, y: Token) Token { x }\n"+
				"add = fn(x: Tag, y: Tag) Tag { x }\n")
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

func TestMixedBoundedSelectorPreflightStillVisitsNestedDeclarations(t *testing.T) {
	const text = boundedSelectorTypes + `outer[Count, t: Addable, Count] = fn(n: Count, value: t) Count {
    inner[Count, u: Addable] = fn(x: u) u { x }
    n
}
`
	p, installed, diagnostics := compileBoundedSelectorTest(t, text)
	start := uint32(strings.Index(text, "u: Addable"))
	if installed || len(p.Functions) != 0 || !p.Valid() || len(diagnostics) != 1 || diagnostics[0].Code != "BOUNDED_SELECTOR_UNSUPPORTED" || diagnostics[0].Origin.Primary != (Span{File: 1, Start: start, End: start + 1}) {
		t.Fatalf("expected unsupported diagnostic on the nested binder only:\n%s", p.Dump())
	}
}

func compileBoundedSelectorTest(t *testing.T, text string) (IndexedProgram, bool, []Diagnostic) {
	t.Helper()
	mod, err := parse.Module(source.NewSource([]byte(text), "main.tup"), ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	p, invalid := BuildIndexedProgram([]string{"main.tup"}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}, PrologConfig{})
	for i, name := range []string{"Count", "Tag", "Token"} {
		id := DeclID(100 + i)
		p.Declarations = append(p.Declarations, Declaration{ID: id, Scope: 1, Kind: DeclType, Name: name, Origin: testOrigin()})
		p.Types = append(p.Types, Type{ID: TypeID(id), Kind: TypeNominal, Declaration: id, Name: name, HomeModule: 1, Origin: testOrigin()})
	}
	loaded, report := CompileParsedModuleTypeDeclarations(&p, mod, 1, 1, p.SourceFiles, nextDeclarationID(p.Declarations), nil)
	if len(invalid) != 0 || !loaded || len(report.Diagnostics) != 0 || !p.Valid() {
		t.Fatalf("invalid selector fixture:\n%s", p.Dump())
	}
	installed, diagnostics := CompileParsedModuleFunctionDeclarations(&p, mod, 1, 1, p.SourceFiles, nextDeclarationID(p.Declarations))
	return p, installed, diagnostics
}
