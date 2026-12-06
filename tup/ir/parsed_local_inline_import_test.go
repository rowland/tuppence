package ir

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

func TestLocalInlineImportTypeAlias(t *testing.T) {
	for _, row := range []struct {
		name, rhs, signature, code, path string
		named                            bool
	}{
		{name: "configured root and decoded path", rhs: `import("/\x6fther").RemoteType`, path: "/other"},
		{name: "exported alias alongside named import", rhs: `import("/other").Public`, path: "/other", named: true},
		{name: "private does not fall back", rhs: `import("/other").Private`, code: "TYPE_NOT_FOUND"},
		{name: "missing does not fall back", rhs: `import("/other").Missing`, code: "TYPE_NOT_FOUND"},
		{name: "module not found", rhs: `import("/absent").RemoteType`, code: "IMPORT_NOT_FOUND", path: "/absent"},
		{name: "self import", rhs: `import("main").RemoteType`, code: "IMPORT_SELF", path: "main"},
		{name: "blank path", rhs: `import(" ").RemoteType`, code: "IMPORT_PATH_INVALID"},
		{name: "late signature failure", rhs: `import("/other").RemoteType`, signature: "Missing", code: "BOUNDED_SELECTOR_MISMATCH"},
	} {
		t.Run(row.name, func(t *testing.T) {
			signature := row.signature
			if signature == "" {
				signature = "Local"
			}
			text := `Addable[a] = contract(
    add[a] = fn(a, a) a
)
healthy = fn(x: []Missing) Missing { 1 }
outer = fn() _ {
    Along = Local
    Local = ` + row.rhs + `
    pick[Along, t: Addable, Local] = fn(x: Local, value: t) ` + signature + ` { x }
    1
}
`
			if row.named {
				text = "lib = import(\"/other\")\n" + strings.Replace(text, "    pick[", "    Named = lib.RemoteType\n    pick[", 1)
			}
			mod, err := parse.Module(source.NewSource([]byte(text), "/app/main-b.tup"), ast.NewModule("main"))
			if err != nil {
				t.Fatal(err)
			}
			p, invalid := BuildIndexedProgram([]string{"/app/main-a.tup", "/app/main-b.tup", "/vendor/other.tup"},
				CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "/app/main", ModuleRoots: ModuleResolutionConfig{SearchPaths: []string{"/vendor"}}}, PrologConfig{})
			main, _ := p.Scopes.Find(ScopeID(p.PrimaryModule))
			other, _ := p.Scopes.Find(2)
			for i, name := range []string{"RemoteType", "Private", "Private", "Missing"} {
				owner := other
				if i >= 2 {
					owner = main
				}
				id := DeclID(100 + i)
				p.Declarations = append(p.Declarations, Declaration{ID: id, Scope: owner.ID, Kind: DeclType, Name: name, Exported: i == 0, Origin: owner.Origin})
				p.Types = append(p.Types, Type{ID: TypeID(200 + i), Kind: TypeNominal, Declaration: id, HomeModule: owner.Module, Name: name, Origin: owner.Origin})
			}
			p.Declarations = append(p.Declarations, Declaration{ID: 104, Scope: other.ID, Kind: DeclType, Name: "Public", Exported: true, Origin: other.Origin})
			p.Aliases = append(p.Aliases, TypeAlias{Declaration: 104, Target: 201, Origin: other.Origin})
			imports, diagnostics := CollectModuleImports(mod, main.Module, p.Modules, p.ModuleResolution, p.SourceFiles)
			p.Modules[0].Imports = imports
			if len(invalid) != 0 || len(diagnostics) != 0 || (len(imports) == 1) != row.named || !p.Valid() {
				t.Fatalf("invalid fixture: %v %v\n%s", invalid, diagnostics, p.Dump())
			}
			initial := p
			start := strings.Index(text, row.rhs)
			span := Span{File: 2, Start: uint32(start), End: uint32(start + len(row.rhs))}
			installed, diagnostics := CompileParsedModuleFunctionDeclarations(&p, mod, main.Module, main.ID, p.SourceFiles, nextDeclarationID(p.Declarations))
			if row.code != "" {
				if row.code == "BOUNDED_SELECTOR_MISMATCH" {
					span.Start = uint32(strings.Index(text, "pick[Along")) + uint32(len("pick["))
					span.End = span.Start + uint32(len("Along"))
				}
				if installed || len(diagnostics) != 1 || diagnostics[0].Code != row.code || diagnostics[0].Origin.Primary != span || !p.Valid() {
					t.Fatalf("expected %s at %+v:\n%s", row.code, span, p.Dump())
				}
				if row.path != "" && diagnostics[0].ImportPath != row.path {
					t.Errorf("diagnostic lost requested path: %+v", diagnostics[0])
				}
				if row.code == "IMPORT_NOT_FOUND" && (!slices.Equal(diagnostics[0].ImportCandidates, []string{"/vendor/absent"}) || !slices.Equal(diagnostics[0].ImportSearchRoots, []string{"/vendor"})) {
					t.Errorf("wrong resolution evidence: %+v", diagnostics[0])
				}
				p.Diagnostics = nil
				if !reflect.DeepEqual(p, initial) {
					t.Fatalf("function batch leaked records:\n%s", p.Dump())
				}
				return
			}
			wantType, wantAliasCount := TypeID(200), 3
			if row.named {
				wantType, wantAliasCount = 201, 4
			}
			if !installed || len(diagnostics) != 0 || !p.Valid() || len(p.Functions) != 3 || len(p.Aliases) != wantAliasCount || len(p.Types) != len(initial.Types)+2 {
				t.Fatalf("expected valid local aliases and signatures:\n%s", p.Dump())
			}
			pick := p.Functions[2]
			decl, _ := p.Declarations.Find(pick.Declaration)
			if row.named {
				if typ, ok := p.ResolveTypeName(decl.Scope, "Named"); !ok || typ != 200 {
					t.Fatalf("named import did not retain its own binding:\n%s", p.Dump())
				}
			}
			if pick.Result != wantType || pick.Parameters[0].Type != wantType || p.Aliases[1].Target != wantType || p.Aliases[2].Target != wantType {
				t.Fatalf("expected selector, alias and signature to reuse nominal identity:\n%s", p.Dump())
			}
			if _, visible := p.ResolveTypeName(main.ID, "Local"); visible || len(p.FindTypeCandidates(decl.Scope, "RemoteType")) != 0 ||
				len(p.findQualifiedSelectorTypeCandidates(decl.Scope, "other", "RemoteType")) != 0 || !reflect.DeepEqual(p.Modules, initial.Modules) || len(p.ImportAliases) != 0 {
				t.Fatalf("inline import leaked a binding:\n%s", p.Dump())
			}
			ref := p.TypeReferences[1]
			if ref.Reference.Origin.Primary != span || ref.Type != wantType || ref.Qualifier != "" || ref.ImportModule != other.Module || ref.ImportPath != row.path {
				t.Fatalf("incorrect inline import reference: %+v", ref)
			}
			if !strings.Contains(p.Dump(), `import_path="`+row.path+`" import_module=2`) {
				t.Fatalf("missing decoded path and target provenance:\n%s", p.Dump())
			}
			forged := p
			forged.ModuleResolution.SearchPaths = nil
			forged.Modules = slices.Clone(p.Modules)
			forged.Modules[0].Imports = nil // The named import must not be the reason validation fails.
			if forged.Valid() {
				t.Error("accepted an inline import that no longer resolves with current configuration")
			}
			for _, mutation := range []struct {
				name string
				edit func(*ResolvedTypeReference)
			}{
				{"wrong target", func(r *ResolvedTypeReference) { r.ImportModule = p.PrimaryModule }},
				{"self import", func(r *ResolvedTypeReference) { r.ImportModule, r.ImportPath = p.PrimaryModule, "main" }},
				{"stripped path", func(r *ResolvedTypeReference) { r.ImportPath = "" }},
				{"stripped provenance", func(r *ResolvedTypeReference) { r.ImportPath, r.ImportModule = "", 0 }},
				{"mixed qualifier", func(r *ResolvedTypeReference) { r.Qualifier = "lib" }},
				{"private member", func(r *ResolvedTypeReference) { r.Reference.Name = "Private" }},
				{"orphan", func(r *ResolvedTypeReference) { r.Reference.Origin.Primary = Span{File: 2} }},
			} {
				forged := p
				forged.TypeReferences = slices.Clone(p.TypeReferences)
				mutation.edit(&forged.TypeReferences[1])
				if forged.Valid() {
					t.Errorf("snapshot accepted %s", mutation.name)
				}
			}
		})
	}
}

func TestInlineImportTypeAliasUnsupportedContexts(t *testing.T) {
	for _, row := range []struct{ name, text string }{
		{"module", `Local = import("other").RemoteType`},
		{"export", `Local: import("other").RemoteType`},
		{"unmodeled function body", "outer = fn() _ {\nLocal = import(\"other\").RemoteType\n1\n}"},
		{"unmodeled control flow", "outer = fn() _ {\nif true {\nLocal = import(\"other\").RemoteType\n1\n}\npick = fn() _ { 1 }\n1\n}"},
	} {
		t.Run(row.name, func(t *testing.T) {
			mod, err := parse.Module(source.NewSource([]byte(row.text+"\n"), "main.tup"), ast.NewModule("main"))
			if err != nil {
				t.Fatal(err)
			}
			p, report, invalid := BuildIndexedProgramWithParsedModulesReport([]string{"main.tup"}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}, PrologConfig{}, map[ModuleID]*ast.Module{1: mod}, nil)
			start := uint32(strings.Index(row.text, "import("))
			want := Span{File: 1, Start: start, End: start + uint32(len(`import("other").RemoteType`))}
			if len(invalid) != 0 || !p.Valid() || len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "INLINE_IMPORT_TYPE_ALIAS_UNSUPPORTED" || report.Diagnostics[0].Origin.Primary != want || len(p.Functions) != 0 || len(p.Aliases) != 0 {
				t.Fatalf("expected explicit unsupported diagnostic without installation:\n%s", p.Dump())
			}
		})
	}
}
