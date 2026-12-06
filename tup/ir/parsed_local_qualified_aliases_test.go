package ir

import (
	"slices"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

func TestParsedBlankImportPath(t *testing.T) {
	for _, path := range []string{`""`, `"   "`} {
		text := "m = import(" + path + ")\n"
		mod, err := parse.Module(source.NewSource([]byte(text), "main.tup"), ast.NewModule("main"))
		if err != nil {
			t.Fatal(err)
		}
		p, report, invalid := BuildIndexedProgramWithParsedModulesReport([]string{"main.tup"}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main", ModuleRoots: ModuleResolutionConfig{SearchPaths: []string{"/vendor"}}}, PrologConfig{}, map[ModuleID]*ast.Module{1: mod}, nil)
		if len(invalid) != 0 || !report.Valid() || len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "IMPORT_PATH_INVALID" || !p.Valid() || len(p.Modules[0].Imports) != 0 {
			t.Fatalf("expected an invalid-path diagnostic and no import binding, got %+v\n%s", report, p.Dump())
		}
	}
}

func TestLocalQualifiedTypeAlias(t *testing.T) {
	for _, row := range []struct {
		name, rhs, signature, code string
	}{
		{name: "exported nominal", rhs: "other_module.RemoteType", signature: "Local"},
		{name: "exported alias", rhs: "other_module.Public", signature: "Local"},
		{name: "hidden original with local namesake", rhs: "other_module.Private", signature: "Local", code: "TYPE_NOT_FOUND"},
		{name: "missing member with local namesake", rhs: "other_module.Missing", signature: "Local", code: "TYPE_NOT_FOUND"},
		{name: "module name is not import name", rhs: "other.RemoteType", signature: "Local", code: "TYPE_NOT_FOUND"},
		{name: "selector identity mismatch", rhs: "other_module.RemoteType", signature: "RemoteType", code: "BOUNDED_SELECTOR_MISMATCH"},
		{name: "multi-hop unsupported", rhs: "other_module.sub.RemoteType", signature: "Local", code: "LOCAL_TYPE_DECLARATION_UNSUPPORTED"},
	} {
		t.Run(row.name, func(t *testing.T) {
			text := `other_module = import("other")
Addable[a] = contract(
    add[a] = fn(a, a) a
)
outer = fn() _ {
    Along = Local
    Local = ` + row.rhs + `
    pick[Along, t: Addable, Local] = fn(x: Local, value: t) ` + row.signature + ` { x }
    1
}
`
			mod, err := parse.Module(source.NewSource([]byte(text), "main-b.tup"), ast.NewModule("main"))
			if err != nil {
				t.Fatal(err)
			}
			p, invalid := BuildIndexedProgramWithParsedModules([]string{"main-a.tup", "main-b.tup", "other.tup"},
				CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}, PrologConfig{}, map[ModuleID]*ast.Module{1: mod})
			main, _ := p.Scopes.Find(ScopeID(p.PrimaryModule))
			other, _ := p.Scopes.Find(2)
			for i, name := range []string{"RemoteType", "Private", "RemoteType", "Private", "Missing"} {
				owner := main
				if i < 2 {
					owner = other
				}
				id := DeclID(100 + i)
				p.Declarations = append(p.Declarations, Declaration{ID: id, Scope: owner.ID, Kind: DeclType, Name: name, Exported: i == 0, Origin: owner.Origin})
				p.Types = append(p.Types, Type{ID: TypeID(200 + i), Kind: TypeNominal, Declaration: id, HomeModule: owner.Module, Name: name, Origin: owner.Origin})
			}
			p.Declarations = append(p.Declarations, Declaration{ID: 105, Scope: other.ID, Kind: DeclType, Name: "Public", Exported: true, Origin: other.Origin})
			p.Aliases = append(p.Aliases, TypeAlias{Declaration: 105, Target: 201, Origin: other.Origin})
			importer, _ := p.Modules.Find(main.Module)
			if len(invalid) != 0 || len(p.Diagnostics) != 0 || !p.Valid() || len(importer.Imports) != 1 ||
				importer.Imports[0].LocalName != "other_module" || importer.Imports[0].Target != other.Module || importer.Imports[0].Origin.Primary.File != 2 {
				t.Fatalf("invalid parsed import fixture: %+v\n%s", importer.Imports, p.Dump())
			}
			installed, diagnostics := CompileParsedModuleFunctionDeclarations(&p, mod, main.Module, main.ID, p.SourceFiles, nextDeclarationID(p.Declarations))
			if row.code != "" {
				at := row.rhs
				offset := strings.Index(text, at)
				if row.code == "BOUNDED_SELECTOR_MISMATCH" {
					at, offset = "Along", strings.Index(text, "pick[")+len("pick[")
				} else if row.code == "LOCAL_TYPE_DECLARATION_UNSUPPORTED" {
					at, offset = "Local", strings.Index(text, "Local =")
				}
				want := Span{File: 2, Start: uint32(offset), End: uint32(offset + len(at))}
				if installed || len(diagnostics) != 1 || diagnostics[0].Code != row.code || diagnostics[0].Origin.Primary != want ||
					!p.Valid() || len(p.Functions) != 0 || len(p.Aliases) != 1 || len(p.TypeReferences) != 0 || len(p.Scopes) != 4 || len(p.Declarations) != 6 || len(p.Types) != 5 {
					t.Fatalf("expected %s at %+v and no partial installation:\n%s", row.code, want, p.Dump())
				}
				return
			}
			if !installed || len(diagnostics) != 0 || !p.Valid() || len(p.Functions) != 2 || len(p.Aliases) != 3 {
				t.Fatalf("expected a valid scoped alias and signatures:\n%s", p.Dump())
			}
			want := TypeID(200)
			if row.rhs == "other_module.Public" {
				want = 201 // An exported alias does not expose its original private spelling.
			}
			pick := p.Functions[1]
			if pick.Result != want || len(pick.Parameters) != 2 || pick.Parameters[0].Type != want ||
				p.Aliases[1].Target != want || p.Aliases[2].Target != want || len(p.Types) != 6 {
				t.Fatalf("alias, selector and signature must use one existing nominal identity:\n%s", p.Dump())
			}
			rhs := p.TypeReferences[1]
			start := strings.Index(text, row.rhs)
			if rhs.Qualifier != "other_module" || rhs.Reference.Name != strings.TrimPrefix(row.rhs, "other_module.") || rhs.Type != want ||
				rhs.Reference.Origin.Primary != (Span{File: 2, Start: uint32(start), End: uint32(start + len(row.rhs))}) {
				t.Fatalf("incorrect qualified RHS provenance: %+v", rhs)
			}
			orphan := rhs
			orphan.Reference.ID = 42
			orphan.Reference.Origin.Primary = Span{File: 2}
			forged := p
			forged.TypeReferences = append(slices.Clone(p.TypeReferences), orphan)
			if forged.Valid() {
				t.Error("accepted an unowned qualified reference")
			}
			for _, mutation := range []struct {
				name   string
				change func(*ResolvedTypeReference)
			}{
				{"private member", func(r *ResolvedTypeReference) { r.Reference.Name = "Private" }},
				{"different canonical identity", func(r *ResolvedTypeReference) {
					if r.Reference.Name == "Public" {
						r.Reference.Name = "RemoteType"
					} else {
						r.Reference.Name = "Public"
					}
				}},
				{"wrong qualifier", func(r *ResolvedTypeReference) { r.Qualifier = "other" }},
				{"missing qualifier", func(r *ResolvedTypeReference) { r.Qualifier = "" }},
			} {
				forged := p
				forged.TypeReferences = slices.Clone(p.TypeReferences)
				mutation.change(&forged.TypeReferences[1])
				if forged.Valid() {
					t.Errorf("accepted forged RHS provenance: %s", mutation.name)
				}
			}
		})
	}
}
