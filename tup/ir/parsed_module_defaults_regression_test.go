package ir

import (
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

func TestParsedModuleMissingIntegerDefaultIsAtomic(t *testing.T) {
	text := "Foo = type(value: 0)\n"
	src := source.NewSource([]byte(text), "main.tup")
	mod, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	target := CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}
	before, invalid := BuildIndexedProgram([]string{"main.tup"}, target, PrologConfig{})
	if len(invalid) != 0 {
		t.Fatal(invalid)
	}
	p, _, invalid := BuildIndexedProgramWithParsedModulesReport([]string{"main.tup"}, target, PrologConfig{}, map[ModuleID]*ast.Module{1: mod}, map[FileID]*source.Source{1: src})
	if len(invalid) != 0 || len(p.Diagnostics) != 1 || p.Diagnostics[0].Code != "TYPE_DEFAULT_TYPE_NOT_FOUND" {
		t.Fatalf("expected missing Int diagnostic, got invalid=%v diagnostics=%#v", invalid, p.Diagnostics)
	}
	span := p.Diagnostics[0].Origin.Primary
	if span.File != 1 || int(span.End) > len(text) || text[span.Start:span.End] != "0" {
		t.Fatalf("wrong default source span: %#v", span)
	}
	p.Diagnostics = nil
	if p.Dump() != before.Dump() {
		t.Fatalf("failed batch changed index:\nbefore %s\nafter %s", before.Dump(), p.Dump())
	}
}

func TestParsedModuleDefaultsAcrossFiles(t *testing.T) {
	paths := []string{"main-a.tup", "main-b.tup"}
	mod := ast.NewModule("main")
	for i, text := range []string{"Foo = type(value: 0)\n", "Bar = type(value: 1, other: 2)\n"} {
		var err error
		mod, err = parse.Module(source.NewSource([]byte(text), paths[i]), mod)
		if err != nil {
			t.Fatal(err)
		}
	}
	p, invalid := BuildIndexedProgram(paths, CompilationTarget{OS: "linux", Architecture: "amd64", PrimaryPath: "main"}, PrologConfig{})
	if len(invalid) != 0 {
		t.Fatal(invalid)
	}
	origin := testOrigin()
	p.Declarations = append(p.Declarations, Declaration{ID: 20, Scope: 1, Name: "Word", Kind: DeclType, Origin: origin}, Declaration{ID: 21, Scope: 1, Name: "new", Kind: DeclFunction, OwnerType: 20, Origin: origin})
	p.Types = append(p.Types, Type{ID: 20, Name: "Word", Kind: TypeNominal, Declaration: 20, HomeModule: 1, Origin: origin})
	p.Functions = append(p.Functions, Function{ID: 1, Declaration: 21, Parameters: []FunctionParameter{{Storage: StorageI8}}, Result: 20, Storage: StorageI8, Effect: EffectPure, Origin: origin})
	for i := range p.Scopes {
		if p.Scopes[i].ID == 1 {
			p.Scopes[i].Entries = append(p.Scopes[i].Entries, ScopeEntry{Name: "Word", Declaration: 20})
		}
	}
	p.LiteralDefaults = LiteralDefaults{Int: 20, IntConstructor: 1}
	addNumericDefaultAlias(&p, "Int", "Word", 30, 20)
	p.compileParsedModules(map[ModuleID]*ast.Module{1: mod})
	if len(p.Diagnostics) != 0 {
		t.Fatalf("diagnostics: %#v", p.Diagnostics)
	}
	for _, tc := range []struct {
		name     string
		literals []string
		file     FileID
	}{{"Foo", []string{"0"}, 1}, {"Bar", []string{"1", "2"}, 2}} {
		var typ Type
		found := false
		for _, decl := range p.Declarations {
			if decl.Name == tc.name && decl.Kind == DeclType {
				for _, alias := range p.Aliases {
					if alias.Declaration == decl.ID {
						typ, found = p.Types.Find(alias.Target)
					}
				}
			}
		}
		if !found || len(typ.ElementDefaults) != len(tc.literals) {
			t.Fatalf("missing %s defaults: %#v\n%s", tc.name, typ, p.Dump())
		}
		ctor, ok := p.functionByDeclaration(typ.DefaultConstructor)
		if !ok || len(ctor.Parameters) != len(tc.literals) {
			t.Fatalf("missing constructor: %#v", typ)
		}
		for i, literal := range tc.literals {
			d, ok := p.Defaults.Find(typ.ElementDefaults[i])
			if !ok || ctor.Parameters[i].Default != d.ID || typ.Elements[i] != 20 {
				t.Fatalf("missing default %s[%d]: %#v", tc.name, i, d)
			}
			expr, ok := p.Expressions.Find(d.Expression)
			if !ok || expr.Literal != LiteralInteger || expr.LiteralText != literal || expr.ResolvedType != 20 || expr.Constructor != 1 || expr.Adaptation != AdaptLiteral || expr.Origin.Primary.File != tc.file {
				t.Fatalf("wrong default expression: %#v", expr)
			}
		}
	}
	if !p.Valid() {
		t.Fatalf("invalid index: %s", p.Dump())
	}
}
