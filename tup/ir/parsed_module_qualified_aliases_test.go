package ir

import (
	"slices"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

func TestMixedModuleTypeBatchDiagnosticsFollowReferenceOrder(t *testing.T) {
	first := Origin{Primary: Span{File: 1, Start: 10, End: 17}}
	second := Origin{Primary: Span{File: 1, Start: 20, End: 30}}
	p := IndexedProgram{Scopes: ScopeTable{{ID: 1, Module: 1, Kind: ScopeModule, Initial: true}}}
	collected := CollectedTypeDeclarations{
		References: []TypeReference{{ID: 1, Scope: 1, Name: "Missing", Origin: first}, {ID: 2, Scope: 1, Name: "Absent", Origin: second}},
		importRHS:  map[TypeReferenceID]collectedTypeImport{2: {qualifier: "lib"}},
	}
	_, diagnostics := p.resolveCollectedModuleTypes(1, collected, nil)
	if len(diagnostics) != 2 || diagnostics[0].Origin.Primary != first.Primary || diagnostics[1].Origin.Primary != second.Primary {
		t.Fatalf("diagnostics out of reference order: %+v", diagnostics)
	}
}

func TestParsedModuleNamedImportTypeAlias(t *testing.T) {
	for _, provider := range []string{"before", "zlater"} {
		for _, row := range []struct{ rhs, code string }{
			{"lib.Count", ""},
			{"lib.Private", "TYPE_NOT_FOUND"},
			{"lib.Missing", "TYPE_NOT_FOUND"},
			{"unknown.Count", "TYPE_NOT_FOUND"},
			{"lib.sub.Count", "TYPE_BODY_UNSUPPORTED"},
			{"lib.Row", "MODULE_TYPE_ALIAS_TARGET_UNSUPPORTED"},
			{"Earlier", ""},
		} {
			t.Run(provider+"/"+row.rhs, func(t *testing.T) {
				const consumerFile = "main-b.tup"
				p, invalid := BuildIndexedProgram([]string{"main-a.tup", consumerFile, provider + ".tup"}, CompilationTarget{
					OS: "linux", Architecture: "amd64", PrimaryPath: "main",
				}, PrologConfig{})
				if len(invalid) != 0 || (p.Modules[0].ID == p.PrimaryModule) != (provider == "zlater") {
					t.Fatalf("wrong module inventory: %v\n%s", invalid, p.Dump())
				}
				main, _ := p.Modules.Find(p.PrimaryModule)
				const seed TypeID = 100
				parsed := make(map[ModuleID]*ast.Module)
				text := `lib = import("` + provider + `")` + "\nEarlier = lib.Count\nImportedType: " + row.rhs + "\n"
				if row.code == "" {
					text += "pick = fn(x: ImportedType) Earlier {\nLocal = ImportedType\ninner = fn(y: Local) Local { y }\nx\n}\n"
				} else {
					text += "otherwise_valid = fn() _ { 1 }\n"
				}
				for _, m := range p.Modules {
					file, input, names := provider+".tup", "Count: Seed\nPrivate = Seed\nRow: type (x: Seed, y: Seed)\n", []string{"Seed"}
					first := DeclID(seed)
					if m.ID == main.ID {
						file, input, names, first = consumerFile, text, []string{"Count", "Private", "Missing"}, 110
					}
					for i, name := range names {
						id := first + DeclID(i)
						p.Declarations = append(p.Declarations, Declaration{ID: id, Scope: ScopeID(m.ID), Name: name, Kind: DeclType, Origin: m.Origin})
						p.Types = append(p.Types, Type{ID: TypeID(id), Kind: TypeNominal, Declaration: id, HomeModule: m.ID, Name: name, Origin: m.Origin})
					}
					var err error
					parsed[m.ID], err = parse.Module(source.NewSource([]byte(input), file), ast.NewModule(m.Name))
					if err != nil {
						t.Fatal(err)
					}
				}
				start := uint32(strings.Index(text, "ImportedType: ") + len("ImportedType: "))
				want := Span{Start: start, End: start + uint32(len(row.rhs))}
				for _, file := range p.SourceFiles {
					if file.Path == consumerFile {
						want.File = file.ID
					}
				}
				p.compileParsedModules(parsed)
				if row.code != "" {
					if len(p.Diagnostics) != 1 || p.Diagnostics[0].Code != row.code || p.Diagnostics[0].Origin.Primary != want || !p.Valid() ||
						len(p.Declarations) != 8 || len(p.Aliases) != 3 || len(p.TypeReferences) != 4 || len(p.Types) != 5 || len(p.Functions) != 1 {
						t.Fatalf("expected %s at %+v, with no consumer type batch published:\n%s", row.code, want, p.Dump())
					}
					return
				}
				if len(p.Diagnostics) != 0 || !p.Valid() || len(p.Functions) != 3 || len(p.Types) != 5 {
					t.Fatalf("expected valid aliases and signatures without a new type identity:\n%s", p.Dump())
				}
				for _, fn := range p.Functions {
					if fn.GeneratedConstructor {
						continue
					}
					if fn.Result != seed || len(fn.Parameters) != 1 || fn.Parameters[0].Type != seed {
						t.Fatalf("signature did not reuse the provider type:\n%s", p.Dump())
					}
				}
				if imported, _ := p.ResolveTypeName(ScopeID(main.ID), "ImportedType"); imported != seed || len(p.FindTypeCandidates(ScopeID(main.ID), "Seed")) != 0 {
					t.Fatalf("alias not visible, or provider's private name leaked:\n%s", p.Dump())
				}
				for _, decl := range p.Declarations {
					if decl.Name == "ImportedType" {
						alias, ok := p.Aliases.Find(decl.ID)
						declSpan := Span{File: want.File, Start: start - uint32(len("ImportedType: ")), End: want.End}
						if !decl.Exported || !ok || alias.Target != seed || alias.Origin.Primary != want || decl.Origin.Primary != declSpan {
							t.Fatalf("incorrect alias export or provenance:\n%s", p.Dump())
						}
					}
				}
				for i, rhs := range p.TypeReferences {
					if rhs.Qualifier != "lib" || (row.rhs != "Earlier" && rhs.Reference.Origin.Primary != want) {
						continue
					}
					if rhs.Reference.Name != "Count" || rhs.Type != seed {
						t.Fatalf("incorrect RHS reference: %+v", rhs)
					}
					forged := p
					forged.TypeReferences = slices.Clone(p.TypeReferences)
					forged.TypeReferences[i].Reference.Name = "Private" // Same canonical ID, but not exported.
					if forged.Valid() {
						t.Fatal("accepted a forged reference to a private provider member")
					}
					return
				}
				t.Fatal("missing qualified alias RHS reference")
			})
		}
	}
}

// Lowering does not yet create nominal Seed types from parsed source.
func compileTypeAliasFixture(t *testing.T, inputs ...string) IndexedProgram {
	t.Helper()
	files := []string{"main.tup", "zlib.tup"}[:len(inputs)]
	p, invalid := BuildIndexedProgram(files, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}, PrologConfig{})
	if len(invalid) != 0 {
		t.Fatal(invalid)
	}
	parsed := make(map[ModuleID]*ast.Module)
	for i, m := range p.Modules {
		id := DeclID(100 + i)
		p.Declarations = append(p.Declarations, Declaration{ID: id, Scope: ScopeID(m.ID), Name: "Seed", Kind: DeclType, Exported: m.Name == "zlib", Origin: m.Origin})
		p.Types = append(p.Types, Type{ID: TypeID(id), Declaration: id, HomeModule: m.ID, Name: "Seed", Kind: TypeNominal, Origin: m.Origin})
		var err error
		parsed[m.ID], err = parse.Module(source.NewSource([]byte(inputs[i]), files[i]), ast.NewModule(m.Name))
		if err != nil {
			t.Fatal(err)
		}
	}
	p.compileParsedModules(parsed)
	return p
}

func TestParsedModuleNamedImportTypeAliasStructuralSiblings(t *testing.T) {
	for _, row := range []struct {
		rhs, shape string
		kind       TypeKind
	}{
		{"[]Seed", "[]Seed", TypeArray},
		{"[2]Seed", "[2]Seed", TypeArray},
		{"Seed | []Seed", "Seed | []Seed", TypeUnion},
		{"type (x: Seed, y: Seed)", "(x: Seed, y: Seed)", TypeTuple},
	} {
		t.Run(row.rhs, func(t *testing.T) {
			text := "lib = import(\"zlib\")\nImported = lib.Count\nRows = " + row.rhs + "\n"
			p := compileTypeAliasFixture(t, text, "Count: Seed\n")
			if len(p.Diagnostics) != 0 || !p.Valid() {
				t.Fatalf("expected qualified alias with structural sibling:\n%s", p.Dump())
			}
			if imported, _ := p.ResolveTypeName(ScopeID(p.PrimaryModule), "Imported"); imported != 101 {
				t.Fatalf("expected Imported to reuse zlib.Seed, got %v", imported)
			}
			for _, decl := range p.Declarations {
				if decl.Name != "Rows" {
					continue
				}
				alias, ok := p.Aliases.Find(decl.ID)
				typ, found := p.Types.Find(alias.Target)
				start := uint32(strings.LastIndex(text, row.shape))
				want := Span{File: decl.Origin.Primary.File, Start: start, End: start + uint32(len(row.shape))}
				if !ok || !found || typ.ID != TypeID(decl.ID) || typ.Kind != row.kind || typ.Origin.Primary != want || alias.Origin.Primary != want || !decl.Origin.Primary.contains(want) {
					t.Fatalf("expected source-backed structural root:\n%s", p.Dump())
				}
				switch row.kind {
				case TypeArray:
					fixed := row.rhs == "[2]Seed"
					if typ.Element != 100 || typ.FixedLength != fixed || (fixed && typ.Length != 2) {
						t.Fatalf("wrong array element or bound: %+v", typ)
					}
				case TypeUnion:
					if len(typ.Elements) != 2 || typ.Elements[0] != 100 {
						t.Fatalf("wrong union members: %+v", typ)
					}
					child, ok := p.Types.Find(typ.Elements[1])
					if !ok || child.Kind != TypeArray || child.Element != 100 {
						t.Fatalf("wrong nested array in union: %+v", child)
					}
				case TypeTuple:
					if !slices.Equal(typ.Elements, []TypeID{100, 100}) || !slices.Equal(typ.ElementNames, []string{"x", "y"}) {
						t.Fatalf("wrong tuple elements: %+v", typ)
					}
				}
				forged := p
				forged.Aliases = slices.Clone(p.Aliases)
				for i := range forged.Aliases {
					if forged.Aliases[i].Declaration == decl.ID {
						forged.Aliases[i].Origin.Primary.Start++
					}
				}
				if forged.Valid() {
					t.Fatal("accepted a mismatched structural alias origin")
				}
				return
			}
			t.Fatal("missing structural sibling")
		})
	}
}

func TestParsedModuleUnqualifiedTypeReferencesRemainBestEffort(t *testing.T) {
	const text = "Good = Seed\nBad = Missing\nworks = fn() _ { 1 }\n"
	p := compileTypeAliasFixture(t, text)
	want := Span{File: 1, Start: uint32(strings.Index(text, "Missing")), End: uint32(strings.Index(text, "Missing") + len("Missing"))}
	if !p.Valid() || len(p.Diagnostics) != 1 || p.Diagnostics[0].Code != "TYPE_NOT_FOUND" || p.Diagnostics[0].Origin.Primary != want ||
		len(p.Aliases) != 1 || p.Aliases[0].Target != 100 || len(p.TypeReferences) != 1 || p.TypeReferences[0].Reference.Name != "Seed" ||
		len(p.Functions) != 1 || len(p.Declarations) != 4 {
		t.Fatalf("expected Good and works to install despite Bad's unresolved RHS:\n%s", p.Dump())
	}
	good, _ := p.Declarations.Find(p.Aliases[0].Declaration)
	works, _ := p.Declarations.Find(p.Functions[0].Declaration)
	if good.Name != "Good" || works.Name != "works" {
		t.Fatalf("installed the wrong declarations:\n%s", p.Dump())
	}
}

func TestParsedModuleNamedImportTypeAliasChecksAllRHSsAfterProviderError(t *testing.T) {
	const text = "lib = import(\"zlib\")\nImported = lib.Count\nOther = lib.Missing\nworks = fn() _ { 1 }\n"
	for _, row := range []struct {
		bad, providerCode string
		providerInstalled bool
	}{
		{"Missing", "TYPE_NOT_FOUND", true},
		{"[size]Seed", "TYPE_BODY_INVALID", false},
	} {
		t.Run(row.bad, func(t *testing.T) {
			provider := "Count: Seed\nBad = " + row.bad + "\nprovider_works = fn() _ { 1 }\n"
			p := compileTypeAliasFixture(t, text, provider)
			type diagnostic struct{ file, code, rhs string }
			want := []diagnostic{{"zlib.tup", row.providerCode, row.bad}}
			if !row.providerInstalled {
				want = append(want, diagnostic{"main.tup", "MODULE_TYPE_ALIAS_DEPENDENCY_FAILED", "lib.Count"})
			}
			want = append(want, diagnostic{"main.tup", "TYPE_NOT_FOUND", "lib.Missing"})
			if !p.Valid() || len(p.Diagnostics) != len(want) || len(p.Functions) != 1 || len(p.Types) != 2 {
				t.Fatalf("expected provider and consumer diagnostics without partial consumer publication:\n%s", p.Dump())
			}
			if fn, _ := p.Declarations.Find(p.Functions[0].Declaration); fn.Name != "provider_works" {
				t.Fatalf("expected only the unqualified provider's function to install: %+v", fn)
			}
			for i, d := range p.Diagnostics {
				file, _ := p.SourceFiles.Find(d.Origin.Primary.File)
				sourceText := text
				if file.Path == "zlib.tup" {
					sourceText = provider
				}
				start := strings.Index(sourceText, want[i].rhs)
				if file.Path != want[i].file || d.Code != want[i].code || d.Origin.Primary.Start != uint32(start) || d.Origin.Primary.End != uint32(start+len(want[i].rhs)) {
					t.Fatalf("diagnostic %d: expected %s at %s:%s, got %+v", i, want[i].code, want[i].file, want[i].rhs, d)
				}
			}
			wantDecls, wantAliases := 3, 0 // The two fixture Seeds and provider_works.
			if row.providerInstalled {
				wantDecls, wantAliases = 5, 1 // The provider's Count and Bad declarations, with Count resolved.
			}
			main, _ := p.Scopes.Find(ScopeID(p.PrimaryModule))
			if len(main.Entries) != 0 || len(p.Declarations) != wantDecls || len(p.Aliases) != wantAliases || len(p.TypeReferences) != wantAliases {
				t.Fatalf("unexpected declarations, aliases or references after failed batch:\n%s", p.Dump())
			}
		})
	}
}

func TestParsedModuleNamedImportTypeAliasRequiresRetainedRHS(t *testing.T) {
	p := compileTypeAliasFixture(t, "lib = import(\"zlib\")\nImported: lib.Seed\n", "")
	if len(p.Diagnostics) != 0 || !p.Valid() || len(p.TypeReferences) != 1 || len(p.Aliases) != 1 ||
		!slices.Equal(p.findExportedModuleTypeCandidates(p.PrimaryModule, "Imported"), []TypeID{101}) {
		t.Fatalf("expected a valid qualified export of zlib.Seed:\n%s", p.Dump())
	}
	if p.Aliases[0].NamedImportRHS != p.TypeReferences[0].Reference.ID || !strings.Contains(p.Dump(), " named_import_rhs=") {
		t.Fatalf("expected a retained RHS link in the alias and dump:\n%s", p.Dump())
	}
	for _, tamper := range []struct {
		name   string
		mutate func(*IndexedProgram)
	}{
		{"remove", func(p *IndexedProgram) { p.TypeReferences = nil }},
		{"retag as unqualified", func(p *IndexedProgram) { p.TypeReferences[0].Qualifier = "" }},
		{"change span", func(p *IndexedProgram) { p.TypeReferences[0].Reference.Origin.Primary.Start++ }},
		{"duplicate", func(p *IndexedProgram) { p.TypeReferences = append(p.TypeReferences, p.TypeReferences[0]) }},
	} {
		t.Run(tamper.name, func(t *testing.T) {
			forged := p
			forged.TypeReferences = slices.Clone(p.TypeReferences)
			tamper.mutate(&forged)
			if forged.Valid() {
				t.Error("qualified alias passed validation without its exact RHS")
			}
			if got := forged.findExportedModuleTypeCandidates(p.PrimaryModule, "Imported"); len(got) != 0 {
				t.Errorf("qualified alias still exposed as an exported candidate: %v", got)
			}
		})
	}
}

func TestParsedModuleNamedImportTypeAliasDependencyCycle(t *testing.T) {
	parsed := make(map[ModuleID]*ast.Module)
	for i, text := range []string{"lib = import(\"beta\")\nFirst: lib.Second\n", "lib = import(\"alpha\")\nSecond: lib.First\n"} {
		name := []string{"alpha", "beta"}[i]
		mod, err := parse.Module(source.NewSource([]byte(text), name+".tup"), ast.NewModule(name))
		if err != nil {
			t.Fatal(err)
		}
		parsed[ModuleID(i+1)] = mod
	}
	p, report, invalid := BuildIndexedProgramWithParsedModulesReport([]string{"alpha.tup", "beta.tup"}, CompilationTarget{
		OS: "linux", Architecture: "amd64", PrimaryPath: "alpha",
	}, PrologConfig{}, parsed, nil)
	if len(invalid) != 0 || !p.Valid() || !report.Valid() || len(p.Declarations) != 0 || len(p.Aliases) != 0 || len(p.TypeReferences) != 0 ||
		!slices.ContainsFunc(report.Diagnostics, func(d Diagnostic) bool { return d.Code == "MODULE_TYPE_ALIAS_DEPENDENCY_CYCLE" }) {
		t.Fatalf("expected an explicit module type dependency cycle without partial publication:\n%s", p.Dump())
	}
}

func TestParsedModuleNamedImportTypeAliasReexport(t *testing.T) {
	files := []string{"alpha.tup", "beta.tup", "leaf.tup"}
	p, invalid := BuildIndexedProgram(files, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "alpha"}, PrologConfig{})
	leaf, _ := p.Modules.Find(3)
	p.Declarations = append(p.Declarations, Declaration{ID: 100, Scope: 3, Name: "Seed", Kind: DeclType, Origin: leaf.Origin})
	p.Types = append(p.Types, Type{ID: 100, Declaration: 100, HomeModule: 3, Name: "Seed", Kind: TypeNominal, Origin: leaf.Origin})
	parsed := make(map[ModuleID]*ast.Module)
	for i, text := range []string{
		"src = import(\"leaf\")\nback = import(\"beta\")\nFirst: src.Count\n",
		"lib = import(\"alpha\")\nSecond: lib.First\npick = fn(x: Second) Second { x }\n",
		"Count: Seed\n",
	} {
		mod, err := parse.Module(source.NewSource([]byte(text), files[i]), ast.NewModule(p.Modules[i].Name))
		if err != nil {
			t.Fatal(err)
		}
		parsed[p.Modules[i].ID] = mod
	}
	p.compileParsedModules(parsed)
	if len(invalid) != 0 || len(p.Diagnostics) != 0 || !p.Valid() || len(p.Functions) != 1 || p.Functions[0].Result != 100 {
		t.Fatalf("expected a valid re-export through only the named intermediate module:\n%s", p.Dump())
	}
	for i := range p.TypeReferences {
		ref := &p.TypeReferences[i]
		if ref.Qualifier == "src" {
			// The lookup still succeeds and gives the same TypeID, but now
			// neither module alias has an independent route to that type.
			ref.Qualifier, ref.Reference.Name = "back", "Second"
			if p.Valid() {
				t.Fatal("accepted a forged qualified re-export cycle")
			}
			return
		}
	}
	t.Fatal("missing parsed re-export reference")
}
