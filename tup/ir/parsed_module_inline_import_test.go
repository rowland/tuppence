package ir

import (
	"slices"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

func buildModuleInlineImportFixture(t *testing.T, paths []string, texts []string, target CompilationTarget) (IndexedProgram, DiagnosticReport) {
	t.Helper()
	index, invalid := BuildIndexedProgram(paths, target, PrologConfig{})
	if len(invalid) != 0 {
		t.Fatal(invalid)
	}
	parsed := make(map[ModuleID]*ast.Module)
	sources := make(map[FileID]*source.Source)
	for _, mod := range index.Modules {
		for _, id := range mod.Files {
			file, _ := index.SourceFiles.Find(id)
			sources[id] = source.NewSource([]byte(texts[slices.Index(paths, file.Path)]), file.Path)
			if parsed[mod.ID] == nil {
				parsed[mod.ID] = ast.NewModule(mod.Name)
			}
			if _, err := parse.Module(sources[id], parsed[mod.ID]); err != nil {
				t.Fatalf("%s: %v", file.Path, err)
			}
		}
	}
	p, report, invalid := BuildIndexedProgramWithParsedModulesReport(paths, target, PrologConfig{}, parsed, sources)
	if len(invalid) != 0 || !report.Valid() || !p.Valid() {
		t.Fatalf("invalid inputs %v or snapshot/report %+v:\n%s", invalid, report, p.Dump())
	}
	return p, report
}

func addImportedLiteralConstructor(t *testing.T, p *IndexedProgram, typeID TypeID) {
	t.Helper()
	typ, ok := p.Types.Find(typeID)
	if !ok {
		t.Fatal("missing constructor owner type")
	}
	owner, ok := p.Declarations.Find(typ.Declaration)
	if !ok {
		t.Fatal("missing constructor owner declaration")
	}
	const declID DeclID = 1 << 27
	const functionID FunctionID = 1 << 27
	p.Declarations = append(p.Declarations, Declaration{ID: declID, Scope: owner.Scope, Name: "new", Kind: DeclFunction, OwnerType: owner.ID, Origin: owner.Origin})
	p.Functions = append(p.Functions, Function{ID: functionID, Declaration: declID, Parameters: []FunctionParameter{{Storage: StorageI32}}, Result: typeID, Storage: StorageI32, Effect: EffectPure, Origin: owner.Origin})
	for i := range p.Scopes {
		if p.Scopes[i].ID == owner.Scope {
			p.Scopes[i].Entries = append(p.Scopes[i].Entries, ScopeEntry{Name: "new", Declaration: declID})
			break
		}
	}
}

func TestParsedModuleInlineImportTypeAlias(t *testing.T) {
	for _, app := range []string{"/app", "/zapp"} {
		t.Run(app, func(t *testing.T) {
			const rhs = `import("/\x6cib").Unit`
			const text = "ImportedType = " + rhs + "\npick = fn(x: ImportedType) ImportedType { x }\n"
			paths := []string{app + "/main-a.tup", app + "/main-b.tup", "/vendor/lib.tup", "/other/lib.tup"}
			target := CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: app + "/main",
				ModuleRoots: ModuleResolutionConfig{SearchPaths: []string{"/vendor", "/other"}}}
			p, report := buildModuleInlineImportFixture(t, paths, []string{"# first file\n", text, "Unit: type ()\n", "Unit: type ()\n"}, target)
			if len(report.Diagnostics) != 0 || len(p.Aliases) != 3 || len(p.Types) != 2 || len(p.TypeReferences) != 3 || len(p.Functions) != 3 || len(p.ImportAliases) != 0 {
				t.Fatalf("expected one inline type alias and signature, with independent provider types:\n%s", p.Dump())
			}
			for _, mod := range p.Modules {
				if len(mod.Imports) != 0 {
					t.Fatalf("unexpected named imports: %+v", mod.Imports)
				}
			}
			main := ScopeID(p.PrimaryModule)
			provider, _ := p.Modules.ResolveImport(p.PrimaryModule, "/lib", target.ModuleRoots)
			mod, _ := p.Modules.Find(provider)
			members := p.findExportedModuleTypeDeclarations(provider, "Unit")
			if mod.ResolutionPath() != "/vendor/lib" || len(members) != 1 {
				t.Fatalf("expected the first resolution candidate's export:\n%s", p.Dump())
			}
			root, _ := p.Aliases.Find(members[0])
			typ, _ := p.Types.Find(root.Target)
			alias, ok := p.ResolveTypeName(main, "ImportedType")
			if !ok || alias != typ.ID || typ.Kind != TypeTuple || typ.ID != TypeID(members[0]) || p.Functions[2].Parameters[0].Type != typ.ID || p.Functions[2].Result != typ.ID ||
				len(p.FindTypeCandidates(main, "Unit")) != 0 || len(p.findQualifiedSelectorTypeCandidates(main, "lib", "Unit")) != 0 {
				t.Fatalf("expected canonical identity through the local spelling only:\n%s", p.Dump())
			}
			refIndex := slices.IndexFunc(p.TypeReferences, func(ref ResolvedTypeReference) bool { return ref.ImportModule.Valid() })
			if refIndex < 0 {
				t.Fatal("missing inline RHS provenance")
			}
			ref := p.TypeReferences[refIndex]
			owner, _ := p.Aliases.Find(DeclID(ref.Reference.ID))
			span := ref.Reference.Origin.Primary
			file, _ := p.SourceFiles.Find(span.File)
			if file.Path != paths[1] || span.Start != uint32(len("ImportedType = ")) || span.End != span.Start+uint32(len(rhs)) || ref.Reference.Name != "Unit" || ref.Reference.Scope != main ||
				ref.Qualifier != "" || ref.ImportPath != "/lib" || ref.ImportModule != provider || ref.Type != typ.ID || owner.InlineImportRHS != ref.Reference.ID ||
				!strings.Contains(p.Dump(), `import_path="/lib"`) || !strings.Contains(p.Dump(), " inline_import_rhs=") {
				t.Fatalf("incorrect inline RHS: %+v\n%s", ref, p.Dump())
			}
			for _, row := range []struct {
				name string
				edit func(*IndexedProgram)
			}{
				{"removed RHS", func(p *IndexedProgram) { p.TypeReferences = slices.Delete(p.TypeReferences, refIndex, refIndex+1) }},
				{"duplicated RHS", func(p *IndexedProgram) { p.TypeReferences = append(p.TypeReferences, ref) }},
				{"dequalified RHS", func(p *IndexedProgram) {
					p.TypeReferences[refIndex].ImportPath, p.TypeReferences[refIndex].ImportModule = "", 0
				}},
				{"relocated RHS", func(p *IndexedProgram) { p.TypeReferences[refIndex].Reference.Origin.Primary.Start++ }},
				{"export is now private", func(p *IndexedProgram) {
					for i := range p.Declarations {
						if p.Declarations[i].ID == members[0] {
							p.Declarations[i].Exported = false
						}
					}
				}},
				{"different first candidate", func(p *IndexedProgram) { p.ModuleResolution.SearchPaths = []string{"/other", "/vendor"} }},
			} {
				t.Run(row.name, func(t *testing.T) {
					forged := p
					forged.TypeReferences = slices.Clone(p.TypeReferences)
					forged.Declarations = slices.Clone(p.Declarations)
					row.edit(&forged)
					if forged.Valid() || len(forged.FindTypeCandidates(main, "ImportedType")) != 0 {
						t.Fatalf("snapshot accepted forged inline alias evidence:\n%s", forged.Dump())
					}
				})
			}
		})
	}
}

func TestParsedModuleInlineImportTypeAliasLiteralConstructor(t *testing.T) {
	p := compileTypeAliasFixture(t, `Local = import("zlib").Seed
pick = fn(x: Local) Local { x }
shadow = fn() _ {
    Local = Seed
    inner = fn(x: Local) Local { x }
    1
}
`, "")
	const localSeed, importedSeed TypeID = 100, 101
	if len(p.Diagnostics) != 0 || !p.Valid() || len(p.Functions) != 3 {
		t.Fatalf("expected a valid parsed alias and constructor fixture:\n%s", p.Dump())
	}
	addImportedLiteralConstructor(t, &p, importedSeed)
	if !p.Valid() {
		t.Fatal(p.Dump())
	}
	main := ScopeID(p.PrimaryModule)
	if got := p.FindTypeCandidates(main, "Local"); !slices.Equal(got, []TypeID{importedSeed}) {
		t.Fatalf("Local must resolve to the imported Seed: %v", got)
	}
	if got := p.FindTypeCandidates(main, "Seed"); !slices.Equal(got, []TypeID{localSeed}) {
		t.Fatalf("the original spelling must still resolve only to the main module's Seed: %v", got)
	}
	if got := p.findQualifiedSelectorTypeCandidates(main, "zlib", "Seed"); len(got) != 0 {
		t.Fatalf("the inline import must not bind a module qualifier: %v", got)
	}
	inner, _ := p.Declarations.Find(p.Functions[2].Declaration)
	if got := p.FindTypeCandidates(inner.Scope, "Local"); !slices.Equal(got, []TypeID{localSeed}) {
		t.Fatalf("the inner Local must shadow the imported one: %v", got)
	}
	for _, tc := range []struct {
		name  string
		scope ScopeID
		arg   CallArgument
		want  []FunctionID
	}{
		{"typed", main, CallArgument{Type: importedSeed}, []FunctionID{p.Functions[0].ID}},
		{"literal", main, CallArgument{Literal: LiteralInteger, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}, []FunctionID{p.Functions[0].ID}},
		{"shadowed literal", inner.Scope, CallArgument{Literal: LiteralInteger, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}, nil},
		{"shadowed typed", inner.Scope, CallArgument{Type: importedSeed}, []FunctionID{p.Functions[0].ID}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			call := CallExpr{ID: 1, Scope: tc.scope, Name: "pick", Arguments: []CallArgument{tc.arg}, Origin: p.Functions[0].Origin}
			if got := p.FindCallCandidates(call); !slices.Equal(got, tc.want) {
				t.Fatalf("pick candidates = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestParsedModuleInlineImportLiteralThroughLocalAlias(t *testing.T) {
	for _, tc := range []struct {
		name, outerAliases, innerAliases string
		copyImported                     bool
		wantVisible                      bool
	}{
		{"surviving copy", "Copy = Imported", "", true, true},
		{"surviving chain", "Middle = Imported\n    Copy = Middle", "Middle = Seed", true, true},
		{"shadowed copy", "Copy = Imported", "Copy = Seed", false, false},
		{"shadowed copy with same target", "Copy = Imported", `Copy = import("zlib").Seed`, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := compileTypeAliasFixture(t, `Imported = import("zlib").Seed
pick = fn(x: Imported) Imported { x }
outer = fn() _ {
    `+tc.outerAliases+`
    inner = fn() _ {
        Imported = Seed
        `+tc.innerAliases+`
        site = fn(x: Copy) Copy { x }
        1
    }
    1
}
`, "")
			const localSeed, importedSeed TypeID = 100, 101
			if len(p.Diagnostics) != 0 || !p.Valid() || len(p.Functions) != 4 {
				t.Fatalf("expected valid parsed alias fixture:\n%s", p.Dump())
			}
			addImportedLiteralConstructor(t, &p, importedSeed)
			if !p.Valid() {
				t.Fatal(p.Dump())
			}
			site, _ := p.Declarations.Find(p.Functions[3].Declaration)
			if got, ok := p.ResolveTypeName(site.Scope, "Imported"); !ok || got != localSeed {
				t.Fatalf("Imported at call site = %v (%v), want local Seed", got, ok)
			}
			wantCopy := localSeed
			var wantLiteral []FunctionID
			wantTyped := []FunctionID{p.Functions[0].ID}
			if tc.copyImported {
				wantCopy = importedSeed
			}
			if tc.wantVisible {
				wantLiteral = wantTyped
			}
			if got, ok := p.ResolveTypeName(site.Scope, "Copy"); !ok || got != wantCopy {
				t.Fatalf("Copy at call site = %v (%v), want %v", got, ok, wantCopy)
			}
			// Model a call inside a block nested in the same function body.
			// Body lowering does not yet emit these block scopes or call records.
			block := ScopeID(1 << 28)
			p.Scopes = append(p.Scopes, Scope{ID: block, Parent: site.Scope, Module: p.PrimaryModule, Kind: ScopeBlock, Origin: site.Origin})
			if !p.Valid() {
				t.Fatalf("invalid nested block fixture:\n%s", p.Dump())
			}
			for _, scope := range []ScopeID{site.Scope, block} {
				call := CallExpr{ID: 1, Scope: scope, Name: "pick", Arguments: []CallArgument{{Literal: LiteralInteger, LiteralApplicability: IntegerLiteralApplicabilityForMagnitude([]byte{1})}}, Origin: site.Origin}
				if got := p.FindCallCandidates(call); !slices.Equal(got, wantLiteral) {
					t.Errorf("scope %d: literal pick candidates = %v, want %v", scope, got, wantLiteral)
				}
				call.Arguments[0] = CallArgument{Type: importedSeed}
				if got := p.FindCallCandidates(call); !slices.Equal(got, wantTyped) {
					t.Errorf("scope %d: typed pick candidates = %v, want %v", scope, got, wantTyped)
				}
			}
		})
	}
}

func TestParsedModuleInlineImportTypeAliasRollback(t *testing.T) {
	for _, row := range []struct{ name, rhs, code, path string }{
		{"private despite local spelling", `import("/lib").Private`, "TYPE_NOT_FOUND", "/lib"},
		{"missing despite local spelling", `import("/lib").Missing`, "TYPE_NOT_FOUND", "/lib"},
		{"unknown path", `import("/absent").Unit`, "IMPORT_NOT_FOUND", "/absent"},
		{"self", `import("main").Private`, "IMPORT_SELF", "main"},
		{"blank path", `import(" ").Unit`, "IMPORT_PATH_INVALID", ""},
	} {
		t.Run(row.name, func(t *testing.T) {
			text := "Private = type ()\nMissing = type ()\nFirst = import(\"/lib\").Unit\nBroken = " + row.rhs + "\nconsumer = fn() _ { 1 }\n"
			p, report := buildModuleInlineImportFixture(t, []string{"/app/main.tup", "/vendor/lib.tup"},
				[]string{text, "Unit: type ()\nPrivate = type ()\nprovider = fn() _ { 1 }\n"},
				CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "/app/main", ModuleRoots: ModuleResolutionConfig{SearchPaths: []string{"/vendor"}}})
			main, _ := p.Scopes.Find(ScopeID(p.PrimaryModule))
			if len(report.Diagnostics) != 1 || len(main.Entries) != 0 || len(p.Types) != 2 || len(p.Aliases) != 2 || len(p.Declarations) != 5 || len(p.TypeReferences) != 0 || len(p.Functions) != 3 || len(p.ImportAliases) != 0 {
				t.Fatalf("expected atomic failure of the consumer batch only:\n%s", p.Dump())
			}
			diagnostic := report.Diagnostics[0]
			start := uint32(strings.Index(text, row.rhs))
			module, _ := p.Modules.Find(p.PrimaryModule)
			if diagnostic.Code != row.code || diagnostic.Origin.Primary != (Span{File: module.Files[0], Start: start, End: start + uint32(len(row.rhs))}) || diagnostic.ImportPath != row.path {
				t.Fatalf("incorrect diagnostic: %+v", diagnostic)
			}
			if row.code == "IMPORT_NOT_FOUND" && (!slices.Equal(diagnostic.ImportCandidates, []string{"/vendor/absent"}) || !slices.Equal(diagnostic.ImportSearchRoots, []string{"/vendor"})) {
				t.Fatalf("incorrect import resolution evidence: %+v", diagnostic)
			}
		})
	}
}

func TestParsedModuleInlineImportTypeAliasChecksOtherRHSsAfterProviderFailure(t *testing.T) {
	const text = `First = import("zlib").Unit
Second = import("zlib").Missing
consumer = fn() _ { 1 }
`
	p, report := buildModuleInlineImportFixture(t, []string{"main.tup", "zlib.tup"},
		[]string{text, "Unit: type ()\nBad = [size]Unit\nprovider = fn() _ { 1 }\n"},
		CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"})
	if len(report.Diagnostics) != 3 || report.Diagnostics[0].Code != "TYPE_BODY_INVALID" || len(p.Aliases) != 0 ||
		len(p.Types) != 0 || len(p.TypeReferences) != 0 || len(p.Declarations) != 1 || p.Declarations[0].Name != "provider" || len(p.Functions) != 1 {
		t.Fatalf("expected provider failure, two consumer errors, and only the unaffected provider signature:\n%s", p.Dump())
	}
	for i, want := range []struct{ code, rhs string }{
		{"MODULE_TYPE_ALIAS_DEPENDENCY_FAILED", `import("zlib").Unit`},
		{"TYPE_NOT_FOUND", `import("zlib").Missing`},
	} {
		d := report.Diagnostics[i+1]
		start := uint32(strings.Index(text, want.rhs))
		if d.Code != want.code || d.ImportPath != "zlib" || d.Origin.Primary != (Span{File: 1, Start: start, End: start + uint32(len(want.rhs))}) {
			t.Fatalf("incorrect RHS diagnostic: %+v", d)
		}
	}
}

func TestParsedModuleInlineImportTypeAliasCoexistsWithOtherImports(t *testing.T) {
	const text = `lib = import("zlib")
(Unit) = import("zlib")
ImportedType = import("zlib").Unit
pick = fn(x: ImportedType) Unit { x }
`
	p, report := buildModuleInlineImportFixture(t, []string{"main.tup", "zlib.tup"}, []string{text, "Unit: type ()\n"},
		CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"})
	main, _ := p.Modules.Find(p.PrimaryModule)
	if len(report.Diagnostics) != 0 || len(main.Imports) != 1 || main.Imports[0].LocalName != "lib" || len(p.ImportAliases) != 1 ||
		p.ImportAliases[0].LocalName != "Unit" || len(p.Types) != 1 || len(p.Functions) != 2 ||
		p.Functions[1].Parameters[0].Type != p.Types[0].ID || p.Functions[1].Result != p.Types[0].ID {
		t.Fatalf("the inline member spelling must not conflict with the explicit selective name or the named import:\n%s", p.Dump())
	}
}
