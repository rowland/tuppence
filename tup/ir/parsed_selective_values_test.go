package ir

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

func TestParsedNamedModuleValueBodyReference(t *testing.T) {
	for _, provider := range []string{"alib", "zlib"} {
		t.Run(provider, func(t *testing.T) {
			consumer := fmt.Sprintf("lib = import(%q)\nuse = fn() _ { return lib.answer }\n", provider)
			p, report := buildSelectiveFunctions(t, provider, "answer: 42\n", consumer)
			if len(report.Diagnostics) != 0 || len(p.Functions) != 1 || len(p.Expressions) != 1 || len(p.ImportAliases) != 0 {
				t.Fatalf("named module value reference not lowered: %s", p.Dump())
			}
			expr := p.Expressions[0]
			fn := p.Functions[0]
			main, _ := p.Modules.Find(p.PrimaryModule)
			start := uint32(strings.LastIndex(consumer, "answer"))
			provider := slices.IndexFunc(p.Declarations, func(decl Declaration) bool { return decl.Name == "answer" })
			qualifierStart := uint32(strings.Index(consumer, "lib.answer"))
			if provider < 0 || expr.Name != "answer" || expr.Declaration != p.Declarations[provider].ID ||
				expr.Origin.Primary != (Span{File: main.Files[0], Start: start, End: start + 6}) ||
				expr.QualifierOrigin.Primary != (Span{File: main.Files[0], Start: qualifierStart, End: qualifierStart + 3}) ||
				expr.ImportOrigin.Primary != main.Imports[0].Origin.Primary || fn.BodyReference != expr.ID ||
				!strings.Contains(p.Dump(), "qualifier=lib") || !p.Valid() {
				t.Fatalf("incorrect named module value reference: %s", p.Dump())
			}
		})
	}
}

func TestParsedInlineModuleValueBodyReference(t *testing.T) {
	for _, provider := range []string{"alib", "zlib"} {
		for _, tc := range []struct {
			name, body string
		}{
			{"bare", fmt.Sprintf("{ import(%q).answer }", provider)},
			{"return", fmt.Sprintf("{ return import(%q).answer }", provider)},
			{"grouped", fmt.Sprintf("{ return ((import(%q).answer)) }", provider)},
		} {
			t.Run(provider+"/"+tc.name, func(t *testing.T) {
				consumer := fmt.Sprintf("use = fn() _ %s\n", tc.body)
				p, report := buildSelectiveFunctions(t, provider, "answer: 42\n", consumer)
				if len(report.Diagnostics) != 0 || len(p.Expressions) != 1 || len(p.ImportAliases) != 0 || !p.Valid() {
					t.Fatalf("inline module value reference not lowered: %s", p.Dump())
				}
				expr := p.Expressions[0]
				main, _ := p.Modules.Find(p.PrimaryModule)
				pathStart := uint32(strings.Index(consumer, fmt.Sprintf("%q", provider)))
				memberStart := uint32(strings.LastIndex(consumer, "answer"))
				providerIndex := slices.IndexFunc(p.Modules, func(module Module) bool { return module.Name == provider })
				if providerIndex < 0 {
					t.Fatal(p.Dump())
				}
				providerModule := p.Modules[providerIndex]
				if expr.Name != "answer" || expr.Qualifier != "" || expr.ImportPath != provider || expr.ImportBinding.Valid() || !expr.ImportModule.Valid() || expr.Declaration == 0 ||
					expr.ImportModule != providerModule.ID || expr.Origin.Primary != (Span{File: main.Files[0], Start: memberStart, End: memberStart + 6}) ||
					expr.ImportOrigin.Primary != (Span{File: main.Files[0], Start: pathStart, End: pathStart + uint32(len(provider)+2)}) {
					t.Fatalf("incorrect inline module value reference: %s", p.Dump())
				}
			})
		}
	}
}

func TestParsedInlineModuleValueBodyReferenceRejectsSelfImport(t *testing.T) {
	p, report := buildSelectiveFunctions(t, "lib", "answer: 42\n", "use = fn() _ { return import(\"main\").answer }\n")
	if len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "IMPORT_SELF" || len(p.Expressions) != 0 || !p.Valid() {
		t.Fatalf("inline self-import was accepted: %s", p.Dump())
	}
}

func TestParsedInlineModuleValueBodyReferenceRejectsUnsupportedForms(t *testing.T) {
	for _, tc := range []struct {
		name, library, body string
	}{
		{"call", "answer: 42\n", "{ import(\"lib\").answer() }"},
		{"arithmetic", "answer: 42\n", "{ return import(\"lib\").answer + 1 }"},
		{"extra member", "answer: 42\n", "{ return import(\"lib\").answer.more }"},
		{"private", "answer = 42\n", "{ return import(\"lib\").answer }"},
		{"missing", "other: 42\n", "{ return import(\"lib\").answer }"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			consumer := "use = fn() _ " + tc.body + "\n"
			p, report := buildSelectiveFunctions(t, "lib", tc.library, consumer)
			if len(report.Diagnostics) != 0 || len(p.Expressions) != 0 || len(p.ImportAliases) != 0 || !p.Valid() {
				t.Fatalf("unsupported inline module value reference was lowered: %s", p.Dump())
			}
		})
	}
}

func TestParsedInlineModuleValueBodyReferenceRollback(t *testing.T) {
	consumer := "good = fn() _ { return import(\"lib\").answer }\nbad = fn() _ { return import(\"lib\").answer + 1 }\n"
	p, report := buildSelectiveFunctions(t, "lib", "answer: 42\n", consumer)
	bodyScopes := slices.Collect(func(yield func(Scope) bool) {
		for _, scope := range p.Scopes {
			if scope.Kind == ScopeFunction && !yield(scope) {
				return
			}
		}
	})
	if len(report.Diagnostics) != 0 || len(p.Functions) != 2 || len(p.Expressions) != 1 || len(bodyScopes) != 1 || !p.Valid() {
		t.Fatal(p.Dump())
	}
}

func TestParsedInlineModuleValueBodyReferenceDecodesImportPath(t *testing.T) {
	p, report := buildSelectiveFunctions(t, "alib", "answer: 42\n", "use = fn() _ { return import(\"a\\x6cib\").answer }\n")
	if len(report.Diagnostics) != 0 || len(p.Expressions) != 1 || p.Expressions[0].ImportPath != "alib" || !p.Valid() {
		t.Fatal(p.Dump())
	}
}

func TestParsedInlineModuleValueBodyReferenceIgnoresFormalShadowing(t *testing.T) {
	p, report := buildSelectiveFunctions(t, "lib", "answer: 42\n", "use = fn(lib: any) _ { return import(\"lib\").answer }\n")
	if len(report.Diagnostics) != 0 || len(p.Expressions) != 1 || !p.Valid() {
		t.Fatal(p.Dump())
	}
}

func TestParsedInlineModuleValueBodyReferenceRejectsEquivalentPathMutation(t *testing.T) {
	filenames := []string{"app/lib.tup", "app/main.tup"}
	texts := []string{"answer: 42\n", "use = fn() _ { return import(\"./lib\").answer }\n"}
	parsed := make(map[ModuleID]*ast.Module)
	sources := make(map[FileID]*source.Source)
	for i, filename := range filenames {
		id := ModuleID(i + 1)
		sources[FileID(id)] = source.NewSource([]byte(texts[i]), filename)
		moduleName, ok := ParseModuleFileName(filename)
		if !ok {
			t.Fatal(filename)
		}
		module, err := parse.Module(sources[FileID(id)], ast.NewModule(moduleName.ModuleName))
		if err != nil {
			t.Fatal(err)
		}
		parsed[id] = module
	}
	p, report, invalid := BuildIndexedProgramWithParsedModulesReport(filenames, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "app/main"}, PrologConfig{}, parsed, sources)
	if len(invalid) != 0 || len(report.Diagnostics) != 0 || len(p.Expressions) != 1 || p.Expressions[0].ImportPath != "./lib" || !p.Valid() {
		t.Fatalf("%v %s", report.Diagnostics, p.Dump())
	}
	forged := p
	forged.Expressions = slices.Clone(p.Expressions)
	forged.Expressions[0].ImportPath = "lib"
	if forged.Valid() {
		t.Fatal("equivalent inline import path mutation was accepted")
	}
}

func TestParsedInlineModuleValueBodyReferenceRejectsForgedProvenance(t *testing.T) {
	p, report := buildSelectiveFunctions(t, "lib", "answer: 42\n", "use = fn() _ { return import(\"lib\").answer }\n")
	if len(report.Diagnostics) != 0 || len(p.Expressions) != 1 || !p.Valid() {
		t.Fatal(p.Dump())
	}
	for _, edit := range []func(*IndexedProgram){
		func(p *IndexedProgram) { p.Expressions[0].ImportPath = "other" },
		func(p *IndexedProgram) { p.Expressions[0].ImportModule = p.PrimaryModule },
		func(p *IndexedProgram) { p.Expressions[0].Declaration = 0 },
		func(p *IndexedProgram) { p.Expressions[0].ImportOrigin = p.Expressions[0].Origin },
	} {
		forged := p
		forged.Expressions = slices.Clone(p.Expressions)
		edit(&forged)
		if forged.Valid() {
			t.Fatal(forged.Dump())
		}
	}
}

func TestParsedInlineModuleValueBodyReferenceRejectsForgedSelfImport(t *testing.T) {
	p, report := buildSelectiveFunctions(t, "lib", "answer: 42\n", "answer: 7\nuse = fn() _ { return import(\"lib\").answer }\n")
	if len(report.Diagnostics) != 0 || len(p.Expressions) != 1 || !p.Valid() {
		t.Fatal(p.Dump())
	}
	mainAnswer := slices.IndexFunc(p.Declarations, func(decl Declaration) bool {
		if decl.Name != "answer" {
			return false
		}
		scope, ok := p.Scopes.Find(decl.Scope)
		return ok && scope.Module == p.PrimaryModule
	})
	if mainAnswer < 0 {
		t.Fatal(p.Dump())
	}
	forged := p
	forged.Expressions = slices.Clone(p.Expressions)
	forged.Expressions[0].ImportPath = "main"
	forged.Expressions[0].ImportModule = p.PrimaryModule
	forged.Expressions[0].Declaration = p.Declarations[mainAnswer].ID
	if forged.Valid() {
		t.Fatal("forged inline self-import was accepted")
	}
}

func TestParsedNamedModuleValueBodyReferenceRequiresIntegerExport(t *testing.T) {
	p, report := buildSelectiveFunctions(t, "lib", "answer: 42\n", "lib = import(\"lib\")\nuse = fn() _ { lib.answer }\n")
	if len(report.Diagnostics) != 0 || len(p.Expressions) != 1 || !p.Valid() {
		t.Fatal(p.Dump())
	}
	provider := slices.IndexFunc(p.Declarations, func(decl Declaration) bool { return decl.Name == "answer" })
	if provider < 0 {
		t.Fatal(p.Dump())
	}
	p.Declarations[provider].IntegerLiteral = nil
	if p.Valid() {
		t.Fatal("qualified reference accepted an exported non-integer value")
	}
}

func TestParsedNamedModuleValueBodyReferenceSyntaxAndVisibility(t *testing.T) {
	for _, tc := range []struct {
		name, library, body string
		want                int
	}{
		{"bare", "answer: 42\n", "{ lib.answer }", 1},
		{"grouped", "answer: 42\n", "{ return ((lib.answer)) }", 1},
		{"call", "answer: 42\n", "{ lib.answer() }", 0},
		{"arithmetic", "answer: 42\n", "{ return lib.answer + lib.answer }", 0},
		{"extra member", "answer: 42\n", "{ return lib.answer.more }", 0},
		{"private", "answer = 42\n", "{ return lib.answer }", 0},
		{"missing", "other: 42\n", "{ return lib.answer }", 0},
		{"formal shadows qualifier", "answer: 42\n", "{ return lib.answer }", 0},
		{"local shadows qualifier", "answer: 42\n", "{ lib = 1\n return lib.answer }", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			consumer := fmt.Sprintf("lib = import(\"lib\")\nuse = fn(%s) _ %s\n", map[bool]string{true: "lib: any", false: ""}[tc.name == "formal shadows qualifier"], tc.body)
			p, report := buildSelectiveFunctions(t, "lib", tc.library, consumer)
			if len(report.Diagnostics) != 0 || len(p.Expressions) != tc.want || !p.Valid() {
				t.Fatalf("unexpected named module reference result: %s", p.Dump())
			}
		})
	}
}

func TestParsedNamedModuleValueBodyReferenceRejectsForgedProvenance(t *testing.T) {
	p, report := buildSelectiveFunctions(t, "lib", "answer: 42\n", "lib = import(\"lib\")\nuse = fn() _ { lib.answer }\n")
	if len(report.Diagnostics) != 0 || len(p.Expressions) != 1 || !p.Valid() {
		t.Fatal(p.Dump())
	}
	mainIndex := slices.IndexFunc(p.Modules, func(module Module) bool { return module.ID == p.PrimaryModule })
	for _, edit := range []func(*IndexedProgram){
		func(p *IndexedProgram) { p.Expressions[0].Qualifier = "other" },
		func(p *IndexedProgram) { p.Modules[mainIndex].Imports[0].Target = p.PrimaryModule },
		func(p *IndexedProgram) { p.Expressions[0].Declaration = 0 },
	} {
		forged := p
		forged.Expressions = slices.Clone(p.Expressions)
		forged.Modules = slices.Clone(p.Modules)
		forged.Modules[mainIndex].Imports = slices.Clone(p.Modules[mainIndex].Imports)
		edit(&forged)
		if forged.Valid() {
			t.Fatal(forged.Dump())
		}
	}
}

func TestParsedNamedModuleValueBodyReferenceRejectsForgedQualifierSpan(t *testing.T) {
	consumer := "lib = import(\"lib\")\nuse = fn() _ { lib.answer }\n"
	p, report := buildSelectiveFunctions(t, "lib", "answer: 42\n", consumer)
	if len(report.Diagnostics) != 0 || len(p.Expressions) != 1 || !p.Valid() {
		t.Fatal(p.Dump())
	}
	expr := p.Expressions[0]
	file := expr.Origin.Primary.File
	forged := p
	forged.Expressions = slices.Clone(p.Expressions)
	forged.Expressions[0].QualifierOrigin = Origin{Primary: Span{File: file, Start: uint32(strings.Index(consumer, "use")), End: uint32(strings.Index(consumer, "use") + 3)}}
	if forged.Valid() {
		t.Fatal("qualified reference accepted a qualifier origin from another same-file span")
	}
}

func TestParsedNamedModuleValueBodyReferenceRejectsAnotherValidModuleQualifier(t *testing.T) {
	texts := map[string]string{
		"lib":   "answer: 42\n",
		"main":  "lib = import(\"lib\")\nfoo = import(\"other\")\nuse = fn() _ { lib.answer }\n",
		"other": "answer: 42\n",
	}
	names := []string{"lib", "main", "other"}
	var filenames []string
	parsed := make(map[ModuleID]*ast.Module)
	sources := make(map[FileID]*source.Source)
	for i, name := range names {
		filename := name + ".tup"
		filenames = append(filenames, filename)
		id := ModuleID(i + 1)
		sources[FileID(id)] = source.NewSource([]byte(texts[name]), filename)
		var err error
		parsed[id], err = parse.Module(sources[FileID(id)], ast.NewModule(name))
		if err != nil {
			t.Fatal(err)
		}
	}
	p, report, invalid := BuildIndexedProgramWithParsedModulesReport(filenames, CompilationTarget{
		OS: "linux", Architecture: "amd64", PrimaryPath: "main",
	}, PrologConfig{}, parsed, sources)
	if len(invalid) != 0 || len(report.Diagnostics) != 0 || len(p.Expressions) != 1 || !p.Valid() {
		t.Fatalf("invalid setup: %v, %s", invalid, p.Dump())
	}
	p.Expressions[0].Qualifier = "foo"
	mainIndex := slices.IndexFunc(p.Modules, func(module Module) bool { return module.ID == p.PrimaryModule })
	if mainIndex < 0 {
		t.Fatal(p.Dump())
	}
	otherImport := slices.IndexFunc(p.Modules[mainIndex].Imports, func(binding ImportBinding) bool { return binding.LocalName == "foo" })
	if otherImport < 0 {
		t.Fatal(p.Dump())
	}
	otherIndex := slices.IndexFunc(p.Modules, func(module Module) bool { return module.Name == "other" })
	if otherIndex < 0 {
		t.Fatal(p.Dump())
	}
	otherAnswer, ok := p.findExportedModuleValue(p.Modules[otherIndex].ID, "answer")
	if !ok {
		t.Fatal(p.Dump())
	}
	p.Expressions[0].ImportModule = p.Modules[mainIndex].Imports[otherImport].Target
	p.Expressions[0].ImportOrigin = p.Modules[mainIndex].Imports[otherImport].Origin
	p.Expressions[0].Declaration = otherAnswer.ID
	if p.Valid() {
		t.Fatal("qualified reference accepted a different valid imported module")
	}
}

func TestParsedNamedModuleValueBodyReferenceRollback(t *testing.T) {
	p, report := buildSelectiveFunctions(t, "lib", "answer: 42\n", "lib = import(\"lib\")\nuse = fn() _ { lib.answer }\n")
	if len(report.Diagnostics) != 0 || len(p.Expressions) != 1 || len(p.Functions) != 1 || !p.Valid() {
		t.Fatal(p.Dump())
	}
	p, report = buildSelectiveFunctions(t, "lib", "answer: 42\nbroken = 1 + 2\n", "lib = import(\"lib\")\nuse = fn() _ { lib.answer }\n")
	if len(report.Diagnostics) != 0 || len(p.Expressions) != 1 || len(p.Functions) != 1 || !p.Valid() {
		t.Fatal(p.Dump())
	}
}

func TestParsedSelectiveValueImport(t *testing.T) {
	const library = "answer: 0x2_a\n"
	for _, provider := range []string{"alib", "zlib"} {
		for _, selection := range []string{"answer", "pick: answer"} {
			t.Run(provider+"/"+selection, func(t *testing.T) {
				consumer := fmt.Sprintf("(%s) = import(%q)\n", selection, provider)
				p, report := buildSelectiveFunctions(t, provider, library, consumer)
				if len(report.Diagnostics) != 0 || len(p.ImportAliases) != 1 || len(p.Declarations) != 1 || len(p.Bindings) != 0 || len(p.Expressions) != 0 {
					t.Fatal(p.Dump())
				}
				alias, decl := p.ImportAliases[0], p.Declarations[0]
				main, _ := p.Modules.Find(p.PrimaryModule)
				if len(main.Imports) != 0 || !decl.Exported || decl.Kind != DeclValue || decl.Name != "answer" ||
					decl.Scope != ScopeID(alias.Module) || alias.Module == main.ID || alias.Declaration != decl.ID ||
					alias.ImportPath != provider || alias.ExportName != decl.Name || alias.LocalName != strings.Split(selection, ":")[0] ||
					alias.Origin.Primary != (Span{File: main.Files[0], Start: 1, End: 1 + uint32(len(selection))}) || len(alias.Overloads) != 0 {
					t.Fatal(p.Dump())
				}
				literal := decl.IntegerLiteral
				if literal == nil || literal.Text != "0x2_a" || literal.Origin.Primary != (Span{File: FileID(alias.Module), Start: 8, End: 13}) {
					t.Fatal(p.Dump())
				}
			})
		}
	}
}

func TestParsedSelectiveValueBodyReference(t *testing.T) {
	for _, provider := range []string{"alib", "zlib"} {
		t.Run(provider, func(t *testing.T) {
			consumer := fmt.Sprintf(`(pick: answer, arg0: answer) = import(%q)
tail = fn() _ { pick }
explicit = fn(other: any) _ { return pick }
positional = fn(any) _ { arg0 }
hidden = fn() _ { answer }
formal = fn(pick: any) _ { return pick }
labeled = fn(arg0: any) _ { arg0 }
local = fn() _ {
    pick = 1
    pick
}
`, provider)
			p, report := buildSelectiveFunctions(t, provider, "answer: 0x2_a\n", consumer)
			if len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "BODY_UNDEFINED_IDENTIFIER" || len(p.Expressions) != 3 || len(p.Bindings) != 0 || len(p.Calls) != 0 || len(p.Declarations) != len(p.Functions)+1 {
				t.Fatal(p.Dump())
			}
			main, _ := p.Modules.Find(p.PrimaryModule)
			for _, tc := range []struct{ function, syntax, name string }{
				{"tail", "{ pick }", "pick"}, {"explicit", "{ return pick }", "pick"}, {"positional", "{ arg0 }", "arg0"},
			} {
				start := uint32(strings.Index(consumer, tc.syntax) + strings.Index(tc.syntax, tc.name))
				want := Span{File: main.Files[0], Start: start, End: start + uint32(len(tc.name))}
				i := slices.IndexFunc(p.Expressions, func(e ReferenceExpr) bool { return e.Origin.Primary == want })
				if i < 0 {
					t.Fatalf("missing %s reference at %+v:\n%s", tc.function, want, p.Dump())
				}
				expr := p.Expressions[i]
				alias := p.ImportAliases[slices.IndexFunc(p.ImportAliases, func(a ImportAlias) bool { return a.LocalName == tc.name })]
				scope, _ := p.Scopes.Find(expr.Scope)
				owner := slices.IndexFunc(p.Functions, func(fn Function) bool { return fn.BodyReference == expr.ID })
				if owner < 0 || expr.Name != tc.name || expr.Declaration != alias.Declaration || expr.Function.Valid() || expr.Value.Valid() ||
					scope.Kind != ScopeFunction || scope.Parent != alias.Scope || scope.Module != main.ID {
					t.Fatal(p.Dump())
				}
				fn := p.Functions[owner]
				decl, _ := p.Declarations.Find(fn.Declaration)
				if decl.Name != tc.function || !fn.ResultPending || fn.Result.Valid() {
					t.Fatal(p.Dump())
				}
			}
		})
	}
}

func TestParsedExportedSelectiveValueBodyReference(t *testing.T) {
	for _, provider := range []string{"alib", "zlib"} {
		t.Run(provider, func(t *testing.T) {
			consumer := fmt.Sprintf(`(pick: answer) = import(%q)
tail: fn() _ { pick }
explicit: fn(other: any) _ { return pick }
hidden: fn() _ { answer }
formal: fn(pick: any) _ { pick }
grouped: fn() _ { return (pick) }
generic[t]: fn(other: t) _ { pick }
`, provider)
			p, report := buildSelectiveFunctions(t, provider, "answer: 42\n", consumer)
			if len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "BODY_UNDEFINED_IDENTIFIER" || len(p.Functions) != 6 || len(p.Expressions) != 3 || len(p.Bindings) != 0 || len(p.ImportAliases) != 1 {
				t.Fatal(p.Dump())
			}
			alias := p.ImportAliases[0]
			main, _ := p.Modules.Find(p.PrimaryModule)
			for _, fn := range p.Functions {
				decl, _ := p.Declarations.Find(fn.Declaration)
				syntax := map[string]string{"tail": "{ pick }", "explicit": "{ return pick }", "grouped": "{ return (pick) }"}[decl.Name]
				if !decl.Exported {
					t.Fatal(p.Dump())
				}
				if syntax == "" {
					if fn.BodyReference.Valid() {
						t.Fatal(p.Dump())
					}
					continue
				}
				start := uint32(strings.Index(consumer, syntax) + strings.Index(syntax, "pick"))
				want := Span{File: main.Files[0], Start: start, End: start + 4}
				expr, ok := p.Expressions.Find(fn.BodyReference)
				scope, _ := p.Scopes.Find(expr.Scope)
				if !ok || expr.Origin.Primary != want || expr.Name != "pick" || expr.Declaration != alias.Declaration ||
					scope.Function != fn.ID || scope.Parent != alias.Scope || scope.Module != main.ID || !fn.ResultPending || fn.Result.Valid() {
					t.Fatal(p.Dump())
				}
			}
		})
	}
}

func TestParsedSelectiveValueBodyReferenceProvenance(t *testing.T) {
	const consumer = `library = import("zlib")
(pick: answer) = import("zlib")
use = fn(other: any) _ { pick }
sibling = fn() _ { nope }
`
	p, report := buildSelectiveFunctions(t, "zlib", "answer: 42\nother: 99\n", consumer)
	if len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "BODY_UNDEFINED_IDENTIFIER" || len(p.Expressions) != 1 || len(p.Functions) != 2 || len(p.ImportAliases) != 1 {
		t.Fatal(p.Dump())
	}
	expr := p.Expressions[0]
	scopeIndex := slices.IndexFunc(p.Scopes, func(s Scope) bool { return s.ID == expr.Scope })
	other := slices.IndexFunc(p.Declarations, func(d Declaration) bool { return d.Kind == DeclValue && d.Name == "other" })
	if scopeIndex < 0 || other < 0 || p.Declarations[other].ID == expr.Declaration {
		t.Fatal(p.Dump())
	}
	for _, tc := range []struct {
		name string
		edit func(*IndexedProgram)
	}{
		{"missing expression", func(p *IndexedProgram) { p.Expressions = nil }},
		{"missing owner", func(p *IndexedProgram) { p.Functions[0].BodyReference = 0 }},
		{"missing spelling", func(p *IndexedProgram) { p.Expressions[0].Name = "" }},
		{"legacy fallback despite named import", func(p *IndexedProgram) {
			p.Functions[0].BodyReference = 0
			p.Expressions[0].Name = ""
		}},
		{"legacy fallback without selective alias", func(p *IndexedProgram) {
			p.Functions[0].BodyReference = 0
			p.Expressions[0].Name = ""
			p.ImportAliases = nil
		}},
		{"missing selective alias despite named import", func(p *IndexedProgram) { p.ImportAliases = nil }},
		{"unbound spelling", func(p *IndexedProgram) { p.Expressions[0].Name = "nope" }},
		{"different export", func(p *IndexedProgram) { p.Expressions[0].Declaration = p.Declarations[other].ID }},
		{"module scope", func(p *IndexedProgram) { p.Expressions[0].Scope = p.ImportAliases[0].Scope }},
		{"sibling function span", func(p *IndexedProgram) {
			span := &p.Expressions[0].Origin.Primary
			span.Start = uint32(strings.Index(consumer, "nope"))
			span.End = span.Start + 4
		}},
		{"shadowing formal", func(p *IndexedProgram) {
			p.Functions[0].Parameters = slices.Clone(p.Functions[0].Parameters)
			p.Functions[0].Parameters[0].Name = "pick"
		}},
		{"missing scope owner", func(p *IndexedProgram) { p.Scopes[scopeIndex].Function = 0 }},
		{"sibling scope owner", func(p *IndexedProgram) { p.Scopes[scopeIndex].Function = p.Functions[1].ID }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			forged := p
			forged.Expressions = slices.Clone(p.Expressions)
			forged.Functions = slices.Clone(p.Functions)
			forged.Scopes = slices.Clone(p.Scopes)
			tc.edit(&forged)
			if forged.Valid() {
				t.Fatal(forged.Dump())
			}
		})
	}
}

func TestParsedSelectiveValueBodyReferenceRequiresDirectSyntax(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       int
	}{
		{"grouped tail", "{ (pick) }", 1},
		{"grouped return operand", "{ return (pick) }", 1},
		{"nested grouping", "{ return (( pick )) }", 1},
		{"grouped operation", "{ return (pick + pick) }", 0},
		{"call", "{ pick() }", 0},
		{"tail with trivia", "{ # (\n pick; # )\n }", 1},
		{"return with trivia", "{ # (\n return pick # )\n }", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			consumer := "(pick: answer) = import(\"lib\")\nuse = fn() _ " + tc.body + "\n"
			p, report := buildSelectiveFunctions(t, "lib", "answer: 42\n", consumer)
			if len(report.Diagnostics) != 0 || len(p.Functions) != 1 || len(p.Expressions) != tc.want ||
				p.Functions[0].BodyReference.Valid() != (tc.want != 0) {
				t.Fatal(p.Dump())
			}
			if tc.want != 0 {
				main, _ := p.Modules.Find(p.PrimaryModule)
				start := uint32(strings.LastIndex(consumer, "pick"))
				expr := p.Expressions[0]
				if expr.Origin.Primary != (Span{File: main.Files[0], Start: start, End: start + 4}) ||
					expr.Name != "pick" || expr.Declaration != p.ImportAliases[0].Declaration {
					t.Fatal(p.Dump())
				}
			}
		})
	}
}

func TestIndexedProgramAllowsLocalIntegerTemplateLegacyReference(t *testing.T) {
	p, _ := buildSelectiveFunctions(t, "lib", "answer: 42\n", "")
	if len(p.Declarations) != 1 || p.Declarations[0].IntegerLiteral == nil {
		t.Fatal(p.Dump())
	}
	decl := p.Declarations[0]
	p.Expressions = ExpressionTable{{ID: 1, Scope: decl.Scope, Declaration: decl.ID, Origin: decl.Origin}}
	if !p.Valid() {
		t.Fatal(p.Dump())
	}
}

func TestParsedSelectiveValueBodyReferenceCannotBypassFormal(t *testing.T) {
	for _, name := range []string{"hide", "arg0"} {
		t.Run(name, func(t *testing.T) {
			consumer := fmt.Sprintf("(%[1]s: answer) = import(\"lib\")\nuse = fn(%[1]s: any) _ { %[1]s }\n", name)
			p, report := buildSelectiveFunctions(t, "lib", "answer: 42\n", consumer)
			if len(report.Diagnostics) != 0 || len(p.Expressions) != 0 || len(p.Functions) != 1 || len(p.ImportAliases) != 1 {
				t.Fatal(p.Dump())
			}
			fn := &p.Functions[0]
			alias := p.ImportAliases[0]
			start := uint32(strings.LastIndex(consumer, name))
			scope := Scope{ID: 3, Module: p.PrimaryModule, Parent: alias.Scope, Kind: ScopeFunction, Origin: fn.Origin, Function: fn.ID}
			if _, exists := p.Scopes.Find(scope.ID); exists {
				t.Fatal("fixture scope ID already in use")
			}
			p.Scopes = append(p.Scopes, scope)
			fn.BodyReference = 1
			p.Expressions = ExpressionTable{{ID: fn.BodyReference, Scope: scope.ID, Declaration: alias.Declaration, Name: name,
				Origin: Origin{Primary: Span{File: fn.Origin.Primary.File, Start: start, End: start + uint32(len(name))}}}}
			if p.Valid() {
				t.Fatal("an imported value bypassed a source formal")
			}
		})
	}
}

func TestParsedFormalVisibilityAgreesWithCallMapping(t *testing.T) {
	const consumer = `(arg0: answer) = import("lib")
named = fn(arg0: any) _ { arg0 }
ordinal = fn(any) _ { arg0 }
`
	p, report := buildSelectiveFunctions(t, "lib", "answer: 42\n", consumer)
	if len(report.Diagnostics) != 0 || len(p.Functions) != 2 || len(p.Expressions) != 1 || len(p.ImportAliases) != 1 {
		t.Fatal(p.Dump())
	}
	named, ordinal := &p.Functions[0], &p.Functions[1]
	if named.BodyReference.Valid() || ordinal.BodyReference != p.Expressions[0].ID {
		t.Fatal(p.Dump())
	}
	alias := p.ImportAliases[0]
	checkCalls := func(name string, fn Function, acceptsLabel bool) {
		t.Helper()
		for _, label := range []string{"", "arg0"} {
			want := label == "" || acceptsLabel
			call := CallExpr{ID: 2, Scope: alias.Scope, Name: name, Origin: fn.Origin,
				Arguments: []CallArgument{{Name: label, Type: fn.Parameters[0].Type}}}
			var candidates []FunctionID
			if want {
				candidates = []FunctionID{fn.ID}
			}
			if got := p.FindCallCandidates(call); !slices.Equal(got, candidates) {
				t.Errorf("%s label %q: candidates %v, want %v", name, label, got, candidates)
			}
			if plan, ok := p.ResolveCallPlan(call, fn.ID); ok != want || ok && (len(plan.Arguments) != 1 || plan.Arguments[0].Parameter != 0) {
				t.Errorf("%s label %q: plan %+v, ok %t, want match %t", name, label, plan, ok, want)
			}
		}
	}
	checkCalls("named", *named, true)
	checkCalls("ordinal", *ordinal, false)

	// Build a source-free snapshot whose explicit formal metadata has been
	// replaced with that of an ordinal formal, and give it the imported use.
	scopeIndex := slices.IndexFunc(p.Scopes, func(s Scope) bool { return s.ID == p.Expressions[0].Scope })
	p.Scopes[scopeIndex].Origin = named.Origin
	p.Scopes[scopeIndex].Function = named.ID
	start := uint32(strings.Index(consumer, "{ arg0 }") + len("{ "))
	p.Expressions[0].Origin.Primary.Start, p.Expressions[0].Origin.Primary.End = start, start+uint32(len("arg0"))
	named.Parameters = slices.Clone(ordinal.Parameters)
	named.BodyReference, ordinal.BodyReference = ordinal.BodyReference, 0
	if !p.Valid() {
		t.Fatal(p.Dump())
	}
	if got, ok := p.ResolveValueReference(p.Expressions[0].Scope, "arg0"); !ok || got != alias.Declaration {
		t.Fatal(p.Dump())
	}
	checkCalls("named", *named, false)
}

func TestParsedSelectiveValueImportLexicalLookup(t *testing.T) {
	const consumer = `lib = import("zlib")
(pick: answer) = import("zlib")
use = fn() _ {
    local = fn() _ { 1 }
    pick
}
shadow = fn() _ {
    pick = fn() _ { 2 }
    pick
}
`
	p, report := buildSelectiveFunctions(t, "zlib", "answer: 42\nother: 99\n", consumer)
	if len(report.Diagnostics) != 0 || len(p.ImportAliases) != 1 || len(p.Functions) != 4 {
		t.Fatal(p.Dump())
	}
	alias := p.ImportAliases[0]
	local, _ := p.Declarations.Find(p.Functions[1].Declaration)
	inner, _ := p.Declarations.Find(p.Functions[3].Declaration)
	use, shadow := local.Scope, inner.Scope
	for _, tc := range []struct {
		scope ScopeID
		name  string
		want  DeclID
	}{
		{alias.Scope, "pick", alias.Declaration},
		{use, "pick", alias.Declaration},
		{shadow, "pick", 0},
		{use, "answer", 0},
		{use, "other", 0},
		{ScopeID(alias.Module), "answer", alias.Declaration},
		{ScopeID(alias.Module), "pick", 0},
	} {
		if got, ok := p.ResolveValueReference(tc.scope, tc.name); got != tc.want || ok != tc.want.Valid() {
			t.Errorf("scope %d name %s: got %d, %t; want %d", tc.scope, tc.name, got, ok, tc.want)
		}
	}
}

func TestParsedSelectiveValueImportShadowedByParameter(t *testing.T) {
	const consumer = `(pick: answer, keep: answer, arg0: answer) = import("lib")
use = fn(pick: any) _ {
    local = fn(any) _ {
        nested = fn() _ { 1 }
        pick
    }
    pick
}
`
	p, report := buildSelectiveFunctions(t, "lib", "answer: 42\n", consumer)
	if len(report.Diagnostics) != 0 || len(p.ImportAliases) != 3 || len(p.Functions) != 3 || !p.Valid() {
		t.Fatal(p.Dump())
	}
	local, _ := p.Declarations.Find(p.Functions[1].Declaration)
	nested, _ := p.Declarations.Find(p.Functions[2].Declaration)
	alias := p.ImportAliases[0]
	if got, ok := p.ResolveValueReference(alias.Scope, "pick"); !ok || got != alias.Declaration {
		t.Fatalf("module lookup: got %d, %t; want %d", got, ok, alias.Declaration)
	}
	for _, scope := range []ScopeID{local.Scope, nested.Scope} {
		if got, ok := p.ResolveValueReference(scope, "pick"); ok || got != 0 {
			t.Errorf("scope %d: parameter should block pick, got %d, %t", scope, got, ok)
		}
		for _, name := range []string{"keep", "arg0"} {
			if got, ok := p.ResolveValueReference(scope, name); !ok || got != alias.Declaration {
				t.Errorf("scope %d: %s got %d, %t; want %d", scope, name, got, ok, alias.Declaration)
			}
		}
	}
}

func TestNestedValueLookupUsesOwningFormalLabels(t *testing.T) {
	const consumer = `(pick: answer, keep: answer) = import("lib")
outer = fn(pick: any) _ {
    local = fn() _ { 1 }
    pick
}
`
	p, _ := buildSelectiveFunctions(t, "lib", "answer: 42\n", consumer)
	outer, local := p.Functions[0], p.Functions[1]
	decl, _ := p.Declarations.Find(local.Declaration)
	outer.Parameters[0].Name = "keep"
	if !p.Valid() {
		t.Fatal(p.Dump())
	}
	if got, ok := p.ResolveValueReference(decl.Scope, "pick"); !ok || got != p.ImportAliases[0].Declaration {
		t.Errorf("renamed formal still shadows pick: got %d, %t", got, ok)
	}
	if got, ok := p.ResolveValueReference(decl.Scope, "keep"); ok || got != 0 {
		t.Errorf("renamed formal should shadow keep: got %d, %t", got, ok)
	}
}

func TestParsedSelectiveValueImportProvenance(t *testing.T) {
	p, _ := buildSelectiveFunctions(t, "zlib", "answer: 42\nother: 99\n", "(pick: answer) = import(\"zlib\")\n")
	if len(p.ImportAliases) != 1 || len(p.Declarations) != 2 {
		t.Fatal(p.Dump())
	}
	alias := p.ImportAliases[0]
	for _, tc := range []struct {
		name string
		edit func(*IndexedProgram)
	}{
		{"wrong export spelling", func(p *IndexedProgram) { p.ImportAliases[0].ExportName = "other" }},
		{"substituted declaration", func(p *IndexedProgram) { p.ImportAliases[0].Declaration = p.Declarations[1].ID }},
		{"wrong path", func(p *IndexedProgram) { p.ImportAliases[0].ImportPath = "main" }},
		{"foreign alias origin", func(p *IndexedProgram) { p.ImportAliases[0].Origin.Primary.File = 2 }},
		{"private target", func(p *IndexedProgram) { p.Declarations[0].Exported = false; p.Declarations[0].IntegerLiteral = nil }},
		{"missing initializer", func(p *IndexedProgram) { p.Declarations[0].IntegerLiteral = nil }},
		{"noninitial alias scope", func(p *IndexedProgram) {
			p.Scopes = slices.Clone(p.Scopes)
			p.Scopes[1].Initial = false
		}},
		{"duplicate alias", func(p *IndexedProgram) { p.ImportAliases = append(p.ImportAliases, alias) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			forged := p
			forged.Declarations = slices.Clone(p.Declarations)
			forged.ImportAliases = slices.Clone(p.ImportAliases)
			tc.edit(&forged)
			if _, ok := forged.ResolveValueReference(alias.Scope, alias.LocalName); forged.Valid() || ok {
				t.Fatal(forged.Dump())
			}
		})
	}
}

func TestParsedSelectiveValueImportFloatLiteralTemplate(t *testing.T) {
	for _, tc := range []struct {
		name, literal string
	}{
		{"decimal", "123_456.789"},
		{"positive_exponent", "1e1"},
		{"zero_exponent", "0e1"},
		{"zero_exponent_overflow", "0e309"},
		{"exponent", "6.02214076e23"},
		{"exponent_only", "3e5"},
		{"overflow", "1e309"},
		{"much_larger_overflow", "9.99e999999999999999999999999999999999999999999999999999999999"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, provider := range []string{"alib", "zlib"} {
				t.Run(provider, func(t *testing.T) {
					consumer := fmt.Sprintf("(pick: answer) = import(%q)\nuse = fn() _ { return import(%q).answer }\n", provider, provider)
					p, report := buildSelectiveFunctions(t, provider, "answer: "+tc.literal+"\n", consumer)
					if len(report.Diagnostics) != 0 || len(p.ImportAliases) != 1 || len(p.Expressions) != 1 || len(p.Declarations) != 2 || !p.Valid() {
						t.Fatalf("diag=%v: %s", report.Diagnostics, p.Dump())
					}
					declIndex := slices.IndexFunc(p.Declarations, func(decl Declaration) bool { return decl.Name == "answer" })
					if declIndex < 0 {
						t.Fatal(p.Dump())
					}
					decl := p.Declarations[declIndex]
					providerFile := FileID(1)
					if provider == "zlib" {
						providerFile = 2
					}
					if decl.ID != p.ImportAliases[0].Declaration || p.Expressions[0].Declaration != decl.ID ||
						decl.FloatLiteral == nil || decl.FloatLiteral.Text != tc.literal ||
						decl.FloatLiteral.Origin.Primary != (Span{File: providerFile, Start: 8, End: 8 + uint32(len(tc.literal))}) {
						t.Fatalf("float template identity/provenance mismatch: %s", p.Dump())
					}
				})
			}
		})
	}
}

func TestParsedNamedModuleFloatValueBodyReference(t *testing.T) {
	for _, provider := range []string{"alib", "zlib"} {
		t.Run(provider, func(t *testing.T) {
			consumer := fmt.Sprintf("lib = import(%q)\nuse = fn() _ { return lib.answer }\n", provider)
			p, report := buildSelectiveFunctions(t, provider, "answer: 1.0e2\n", consumer)
			if len(report.Diagnostics) != 0 || len(p.Expressions) != 1 || len(p.ImportAliases) != 0 || !p.Valid() {
				t.Fatal(p.Dump())
			}
			decl, ok := p.Declarations.Find(p.Expressions[0].Declaration)
			if !ok || decl.FloatLiteral == nil || decl.FloatLiteral.Text != "1.0e2" ||
				p.Expressions[0].Qualifier != "lib" {
				t.Fatal(p.Dump())
			}
		})
	}
}

func TestParsedSelectiveValueImportRejectsForgedFloatLiteralTemplate(t *testing.T) {
	p, report := buildSelectiveFunctions(t, "lib", "answer: 1.0\n", "(pick: answer) = import(\"lib\")\n")
	if len(report.Diagnostics) != 0 || len(p.ImportAliases) != 1 || len(p.Declarations) != 1 || !p.Valid() {
		t.Fatal(p.Dump())
	}
	decl := &p.Declarations[0]
	template := *decl.FloatLiteral
	template.Text = "2"
	decl.FloatLiteral = &template
	if p.Valid() {
		t.Fatal("forged float template spelling was accepted")
	}
	if got, ok := p.ResolveValueReference(p.ImportAliases[0].Scope, p.ImportAliases[0].LocalName); ok || got != 0 {
		t.Fatalf("forged float template resolved through refs: got %d, %t", got, ok)
	}
}

func TestParsedExportedFloatLiteralRejectsMalformedForms(t *testing.T) {
	for _, input := range []string{"answer: 1.2e\n", "answer: 123e\n", "answer: 12.34e-\n"} {
		src := source.NewSource([]byte(input), "lib.tup")
		if _, err := parse.Module(src, ast.NewModule("lib")); err == nil {
			t.Fatalf("malformed float literal was accepted: %q", input)
		}
	}
}

func TestParsedSelectiveValueImportAcceptsOverflowFloatLiteralTemplate(t *testing.T) {
	provider := "answer: 1e309\n"
	p, report := buildSelectiveFunctions(t, "lib", provider, "(pick: answer) = import(\"lib\")\n")
	if len(report.Diagnostics) != 0 || len(p.ImportAliases) != 1 || len(p.Declarations) != 1 || !p.Valid() {
		t.Fatalf("overflow float literal template was rejected: diag=%v dump=%s", report.Diagnostics, p.Dump())
	}
	decl := p.Declarations[0]
	if decl.FloatLiteral == nil || decl.FloatLiteral.Text != "1e309" {
		t.Fatalf("overflow float literal spelling was not preserved: %s", p.Dump())
	}
}

func TestParsedSelectiveValueImportStringLiteralTemplate(t *testing.T) {
	p, report := buildSelectiveFunctions(t, "lib", "answer: \"hello\\nworld\"\n", "(pick: answer) = import(\"lib\")\n")
	if len(report.Diagnostics) != 0 || len(p.ImportAliases) != 1 || len(p.Declarations) != 1 || !p.Valid() {
		t.Fatal(p.Dump())
	}
	decl := p.Declarations[0]
	if decl.StringLiteral == nil || decl.StringLiteral.Text != `"hello\nworld"` || decl.StringLiteral.Value != "hello\nworld" {
		t.Fatal(p.Dump())
	}
	if got, ok := p.ResolveValueReference(p.ImportAliases[0].Scope, "pick"); !ok || got != decl.ID {
		t.Fatal(p.Dump())
	}
}

func TestParsedSelectiveValueImportRejectsForgedStringDecodedValue(t *testing.T) {
	p, report := buildSelectiveFunctions(t, "lib", "answer: \"a\"\n", "(pick: answer) = import(\"lib\")\n")
	if len(report.Diagnostics) != 0 || len(p.ImportAliases) != 1 || len(p.Declarations) != 1 || !p.Valid() {
		t.Fatal(p.Dump())
	}
	template := *p.Declarations[0].StringLiteral
	template.Value = "b"
	p.Declarations[0].StringLiteral = &template
	if p.Valid() {
		t.Fatal("forged string template decoded value was accepted")
	}
	if got, ok := p.ResolveValueReference(p.ImportAliases[0].Scope, "pick"); ok || got != 0 {
		t.Fatalf("forged string template resolved through refs: got %d, %t", got, ok)
	}
}

func TestParsedNamedAndInlineStringValueBodyReferences(t *testing.T) {
	for _, provider := range []string{"alib", "zlib"} {
		t.Run(provider, func(t *testing.T) {
			for _, tc := range []struct {
				name, consumer string
			}{
				{"named", fmt.Sprintf("lib = import(%q)\nuse = fn() _ { return lib.answer }\n", provider)},
				{"inline", fmt.Sprintf("use = fn() _ { return import(%q).answer }\n", provider)},
			} {
				t.Run(tc.name, func(t *testing.T) {
					p, report := buildSelectiveFunctions(t, provider, "answer: \"hello\\tworld\"\n", tc.consumer)
					if len(report.Diagnostics) != 0 || len(p.Expressions) != 1 || !p.Valid() {
						t.Fatal(p.Dump())
					}
					decl, ok := p.Declarations.Find(p.Expressions[0].Declaration)
					if !ok || decl.StringLiteral == nil || decl.StringLiteral.Value != "hello\tworld" {
						t.Fatal(p.Dump())
					}
				})
			}
		})
	}
}

func TestParsedExportedValueStringTemplateRejectsUnsupportedLiteralForms(t *testing.T) {
	for _, library := range []string{
		"answer: `hello`\n",
		"answer: \"hello\\(name)\"\n",
	} {
		p, report := buildSelectiveFunctions(t, "lib", library, "")
		if len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "EXPORTED_VALUE_INITIALIZER_UNSUPPORTED" || len(p.Declarations) != 1 || p.Declarations[0].hasSupportedValueTemplate() {
			t.Fatalf("unexpected unsupported literal result: %s", p.Dump())
		}
	}
}

func TestParsedExportedValueStringTemplateRejectsMalformedStringControls(t *testing.T) {
	for _, input := range []string{"answer: \"bad\\q\"\n", "answer: \"bad\nvalue\"\n"} {
		src := source.NewSource([]byte(input), "lib.tup")
		if _, err := parse.Module(src, ast.NewModule("lib")); err == nil {
			t.Fatalf("malformed string control was accepted: %q", input)
		}
	}
}

func TestParsedSelectiveValueImportIntegerLiteralSyntax(t *testing.T) {
	for _, tc := range []struct {
		valid   string
		invalid []string
	}{
		{"42", []string{"no", "0x"}},
		{"4_2", []string{"1.0", " 42", "42 ", "1 2", "-42"}},
		{"0b1_0", []string{"0b1_2"}},
		{"0o5_2", []string{"0o5_8"}},
		{"0x2_a", []string{"0x2_z", "0x_2a"}},
		{"184467440737095516161844674407370955161", nil},
		{"0xffffffffffffffffffffffffffffffff", nil},
		{"0b1111111111111111111111111111111111111111111111111111111111111111", nil},
	} {
		t.Run(tc.valid, func(t *testing.T) {
			p, report := buildSelectiveFunctions(t, "lib", "answer: "+tc.valid+"\n", "(pick: answer) = import(\"lib\")\n")
			if len(report.Diagnostics) != 0 || len(p.ImportAliases) != 1 || len(p.Declarations) != 1 {
				t.Fatal(p.Dump())
			}
			alias, decl := p.ImportAliases[0], &p.Declarations[0]
			if got, ok := p.ResolveValueReference(alias.Scope, "pick"); !ok || got != alias.Declaration ||
				decl.IntegerLiteral == nil || decl.IntegerLiteral.Text != tc.valid {
				t.Fatal(p.Dump())
			}
			literal := *decl.IntegerLiteral
			decl.IntegerLiteral = &literal
			for _, text := range tc.invalid {
				if len(text) != len(tc.valid) {
					t.Fatalf("test replacement %q must preserve the span length", text)
				}
				literal.Text = text
				if p.Valid() {
					t.Errorf("snapshot accepted %q as an integer literal", text)
				}
				if got, ok := p.ResolveValueReference(alias.Scope, "pick"); ok || got != 0 {
					t.Errorf("lookup accepted %q as an integer literal: got %d, %t", text, got, ok)
				}
			}
		})
	}
}

func TestParsedExportedValueLiteralRequiresModuleBinding(t *testing.T) {
	p, report := buildSelectiveFunctions(t, "zlib", "answer: 42\n", "")
	if len(report.Diagnostics) != 0 || len(p.Declarations) != 1 {
		t.Fatal(p.Dump())
	}
	for i := range p.Scopes {
		if p.Scopes[i].ID == p.Declarations[0].Scope {
			p.Scopes[i].Entries = nil
			p.Scopes[i].Initial = false
		}
	}
	if p.Valid() {
		t.Fatal("exported literal template survived without a module-initial binding")
	}
}

func TestParsedSelectiveValueImportRollback(t *testing.T) {
	const library = "answer: 42\nready: fn() _ { 0 }\nhidden = 1\nbroken: 1 + 2\n"
	const consumer = `(answer, ready, hidden) = import("zlib")
(first: answer, also: ready, missing) = import("zlib")
(second: answer, broken) = import("zlib")
(third: answer, occupied: answer) = import("zlib")
occupied = 0
(safe: answer, run: ready) = import("zlib")
`
	p, report := buildSelectiveFunctions(t, "zlib", library, consumer)
	if len(p.ImportAliases) != 2 || p.ImportAliases[0].LocalName != "safe" || p.ImportAliases[1].LocalName != "run" ||
		len(p.FindCallCandidates(CallExpr{Scope: ScopeID(p.PrimaryModule), Name: "run"})) != 1 {
		t.Fatal(p.Dump())
	}
	for _, tc := range []struct {
		text, code string
		file       FileID
	}{
		{"1 + 2", "EXPORTED_VALUE_INITIALIZER_UNSUPPORTED", 2},
		{"hidden", "SELECTIVE_IMPORT_FUNCTION_NOT_FOUND", 1},
		{"missing", "SELECTIVE_IMPORT_FUNCTION_NOT_FOUND", 1},
		{"broken", "SELECTIVE_IMPORT_VALUE_UNSUPPORTED", 1},
		{"occupied: answer", "IMPORT_NAME_DUPLICATE", 1},
	} {
		text := consumer
		if tc.file == 2 {
			text = library
		}
		start := uint32(strings.Index(text, tc.text))
		want := Span{File: tc.file, Start: start, End: start + uint32(len(tc.text))}
		if !slices.ContainsFunc(report.Diagnostics, func(d Diagnostic) bool { return d.Code == tc.code && d.Origin.Primary == want }) {
			t.Errorf("missing %s at %+v:\n%s", tc.code, want, p.Dump())
		}
	}
}
