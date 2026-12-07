package ir

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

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
