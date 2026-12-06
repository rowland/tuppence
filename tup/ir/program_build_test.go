package ir

import (
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

func TestParsedModuleTypeExportsAvailableToLocalAliases(t *testing.T) {
	for _, provider := range []string{"before", "zlater"} {
		for _, form := range []string{"named", "inline"} {
			for _, name := range []string{"Public", "Private"} {
				t.Run(provider+"/"+form+"/"+name, func(t *testing.T) {
					providerFile := provider + ".tup" // Sorts before or after main.tup.
					prefix, rhs := "", `import("`+provider+`").`+name
					if form == "named" {
						prefix, rhs = `lib = import("`+provider+`")`+"\n", "lib."+name
					}
					text := prefix + "outer = fn() _ {\n    Earlier = " + strings.TrimSuffix(rhs, name) + "Public" +
						"\n    Local = " + rhs + "\n    pick = fn(x: Local) Local { x }\n    1\n}\n"
					p, invalid := BuildIndexedProgram([]string{"main.tup", providerFile}, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}, PrologConfig{})
					parsed := make(map[ModuleID]*ast.Module)
					var consumerFile FileID
					// Give Row declaration ID 0x200000 so its member references
					// overlap the function reference allocator's starting range.
					const seed = 0x1ffffc
					for _, m := range p.Modules {
						path, input := providerFile, "Public: Seed\nPrivate = Seed\nRow: type (left: Seed, right: Seed)\n"
						if m.ID == p.PrimaryModule {
							path, input, consumerFile = "main.tup", text, m.Files[0]
							if (m.ID == p.Modules[0].ID) != (provider == "zlater") {
								t.Fatal("fixture did not exercise the intended module inventory order")
							}
						} else {
							// Parsed module types currently need a pre-existing leaf.
							// Both exported and private aliases must come from source.
							p.Declarations = append(p.Declarations, Declaration{ID: seed, Scope: ScopeID(m.ID), Kind: DeclType, Name: "Seed", Origin: m.Origin})
							p.Types = append(p.Types, Type{ID: seed, Kind: TypeNominal, Declaration: seed, HomeModule: m.ID, Name: "Seed", Origin: m.Origin})
						}
						module, err := parse.Module(source.NewSource([]byte(input), path), ast.NewModule(m.Name))
						if err != nil {
							t.Fatal(err)
						}
						parsed[m.ID] = module
					}
					if len(invalid) != 0 || !p.Valid() {
						t.Fatalf("invalid fixture: %v\n%s", invalid, p.Dump())
					}
					p.compileParsedModules(parsed, nil)
					seen := make(map[TypeReferenceID]bool)
					for _, ref := range p.TypeReferences {
						if seen[ref.Reference.ID] {
							t.Fatalf("duplicate type reference ID %x:\n%s", ref.Reference.ID, p.Dump())
						}
						seen[ref.Reference.ID] = true
					}
					if !seen[0x60000001] || !seen[0x60000002] {
						t.Fatalf("expected the declaration-derived tuple member IDs:\n%s", p.Dump())
					}
					if name == "Private" {
						start := strings.Index(text, rhs)
						span := Span{File: consumerFile, Start: uint32(start), End: uint32(start + len(rhs))}
						if len(p.Diagnostics) != 1 || p.Diagnostics[0].Code != "TYPE_NOT_FOUND" || p.Diagnostics[0].Origin.Primary != span ||
							!p.Valid() || len(p.Functions) != 0 || len(p.Scopes) != 4 || len(p.Declarations) != 4 || len(p.Types) != 2 || len(p.Aliases) != 3 || len(p.TypeReferences) != 4 {
							t.Fatalf("expected a private-member diagnostic and no leaked function batch:\n%s", p.Dump())
						}
						return
					}
					if len(p.Diagnostics) != 0 || !p.Valid() || len(p.Functions) != 2 || len(p.Types) != 2 || len(p.Aliases) != 5 {
						t.Fatalf("expected valid parsed provider and consumer batches:\n%s", p.Dump())
					}
					pick := p.Functions[1]
					if len(pick.Parameters) != 1 || pick.Parameters[0].Type != seed || pick.Result != seed || p.Aliases[3].Target != seed || p.Aliases[4].Target != seed {
						t.Fatalf("local alias and signature must reuse the provider's canonical type:\n%s", p.Dump())
					}
				})
			}
		}
	}
}

func TestBuildIndexedProgramReturnsDiagnosticReport(t *testing.T) {
	target := CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "app/main"}
	references := []TypeReference{{ID: TypeReferenceID(1), Scope: ScopeID(1), Name: "Missing", Origin: Origin{Primary: Span{File: FileID(1), Start: 0, End: 7}}}}
	sources := map[FileID]*source.Source{FileID(1): source.NewSource([]byte("Missing"), "app/main.tup")}
	program, report, invalid := BuildIndexedProgramWithTypeReferencesReport([]string{"app/main.tup"}, target, PrologConfig{}, references, sources)
	if len(invalid) != 0 || len(program.Diagnostics) != 1 || !report.Valid() || len(report.Formatted) != 1 || report.Formatted[0] != "app/main.tup:1:1: error[TYPE_NOT_FOUND]: type \"Missing\" was not found" {
		t.Fatalf("builder diagnostic report is incomplete: program=%#v report=%#v invalid=%v", program, report, invalid)
	}
}

func TestBuildIndexedProgramRecordsTypeReferenceDiagnostics(t *testing.T) {
	target := CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "app/main"}
	program, invalid := BuildIndexedProgramWithTypeReferences([]string{"app/main.tup"}, target, PrologConfig{}, []TypeReference{{ID: TypeReferenceID(1), Scope: ScopeID(1), Name: "Missing", Origin: Origin{Primary: Span{File: FileID(1), Start: 0, End: 7}}}})
	if len(invalid) != 0 || len(program.TypeReferences) != 0 || len(program.Diagnostics) != 1 || program.Diagnostics[0].Code != "TYPE_NOT_FOUND" {
		t.Fatalf("builder must record type-resolution diagnostics: program=%#v invalid=%v", program, invalid)
	}
}

func TestBuildIndexedProgramRequiresPrimaryPath(t *testing.T) {
	program, invalid := BuildIndexedProgram([]string{"app/main.tup"}, CompilationTarget{OS: "linux", Architecture: "amd64"}, PrologConfig{})
	if program.Modules != nil || len(invalid) != 1 || invalid[0] != "primary module path is required" {
		t.Fatalf("missing primary module must be rejected: program=%#v invalid=%v", program, invalid)
	}
}

func TestBuildIndexedProgramRejectsMissingPrologModule(t *testing.T) {
	target := CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "app/main", PrologPaths: []string{"core/missing"}}
	program, invalid := BuildIndexedProgram([]string{"app/main.tup"}, target, PrologConfig{Enabled: true})
	if len(invalid) != 1 || invalid[0] != "core/missing" || program.Valid() {
		t.Fatalf("missing prolog path must be rejected: program=%#v invalid=%v", program, invalid)
	}
	if len(program.Diagnostics) != 1 || program.Diagnostics[0].Code != "PROLOG_MODULE_NOT_FOUND" {
		t.Fatalf("missing prolog path must produce a diagnostic: %#v", program.Diagnostics)
	}
}

func TestBuildIndexedProgramSelectsConfiguredPrologModules(t *testing.T) {
	target := CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "core/math", PrologPaths: []string{"core/math"}}
	program, invalid := BuildIndexedProgram([]string{"core/math.tup", "app/main.tup"}, target, PrologConfig{Enabled: true})
	if len(invalid) != 0 || !program.Valid() || len(program.Prolog.Modules) != 1 {
		t.Fatalf("configured prolog module must be selected: %#v invalid=%v", program, invalid)
	}
	if program.Prolog.Architecture != "amd64" {
		t.Fatal("prolog architecture must come from the compilation target")
	}
}

func TestBuildIndexedProgramWithParsedModulesReportCombinesPipelineDiagnostics(t *testing.T) {
	target := CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "app/main"}
	src := source.NewSource([]byte("Bad = Missing"), "app/main.tup")
	bad := ast.NewTypeDeclaration(ast.NewTypeDeclarationLHS(nil, ast.NewTypeIdentifier("Bad", src, 0, 3), nil), ast.NewTypeReference(nil, ast.NewTypeIdentifier("Missing", src, 6, 7), src, 6, 7))
	bad.SetPos(src, 0, 13)
	module := ast.NewModule("main")
	module.AddSource(src)
	module.AddTopLevelItem(bad)
	sources := map[FileID]*source.Source{FileID(1): src}
	program, report, invalid := BuildIndexedProgramWithParsedModulesReport([]string{"app/main.tup"}, target, PrologConfig{}, map[ModuleID]*ast.Module{ModuleID(1): module}, sources)
	if len(invalid) != 0 || len(program.Diagnostics) != 1 || !report.Valid() || len(report.Formatted) != 1 || report.Formatted[0] != "app/main.tup:1:7: error[TYPE_NOT_FOUND]: type \"Missing\" was not found" {
		t.Fatalf("parsed pipeline report is incomplete: program=%#v report=%#v invalid=%v", program, report, invalid)
	}
}

func TestBuildIndexedProgramUsesOneTargetConfiguration(t *testing.T) {
	target := CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "app/main", ModuleRoots: ModuleResolutionConfig{ProgramRoot: "/program", SearchPaths: []string{"/stdlib"}}}
	program, invalid := BuildIndexedProgram([]string{"app/main.tup", "app/main--linux.tup", "app/main--darwin.tup"}, target, PrologConfig{})
	if len(invalid) != 0 || !program.Valid() {
		t.Fatalf("constructed program must be valid: %#v invalid=%v", program, invalid)
	}
	if program.ModuleResolution.ProgramRoot != "/program" || program.PrimaryModule != ModuleID(1) || len(program.Scopes) != 2 || program.Scopes[0].Initial || program.Scopes[0].Kind != ScopeProlog || !program.Scopes[1].Initial || len(program.SourceFiles) != 2 || len(program.Modules) != 1 {
		t.Fatalf("target configuration was not preserved: %#v", program)
	}
}

func TestBuildIndexedProgramSelectsTargetSpecificPrologFiles(t *testing.T) {
	linux := CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "core/math", PrologPaths: []string{"core/math"}}
	program, invalid := BuildIndexedProgram([]string{"core/math--linux.tup"}, linux, PrologConfig{Enabled: true})
	if len(invalid) != 0 || !program.Valid() || len(program.SourceFiles) != 1 {
		t.Fatalf("linux prolog file must be selected: program=%#v invalid=%v", program, invalid)
	}
	darwin := CompilationTarget{OS: "darwin", Architecture: "arm64", PrimaryPath: "app/main", PrologPaths: []string{"core/math"}}
	program, invalid = BuildIndexedProgram([]string{"core/math--linux.tup", "app/main.tup"}, darwin, PrologConfig{Enabled: true})
	if len(invalid) != 1 || invalid[0] != "core/math" || len(program.Diagnostics) != 1 || program.Diagnostics[0].Code != "PROLOG_MODULE_NOT_FOUND" {
		t.Fatalf("non-matching prolog file must be rejected: program=%#v invalid=%v", program, invalid)
	}
}
