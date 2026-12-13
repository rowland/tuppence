package ir

import (
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

func TestParsedModuleLiteralDefaultsMixedFiles(t *testing.T) {
	paths := []string{"main-a.tup", "main-b.tup"}
	texts := []string{"Foo = type(count: 7, ratio: 1.25)\n", "Bar = type(label: \"hello\\nworld\", ratio: 2.5)\n"}
	mod := ast.NewModule("main")
	for i, text := range texts {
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
	for i, spec := range []struct {
		name, alias string
		storage     StorageKind
	}{{"Word", "Int", StorageI8}, {"Real", "Float", StorageF32}, {"Text", "String", StorageBytes}} {
		id := DeclID(20 + 2*i)
		tid := TypeID(id)
		fid := FunctionID(i + 1)
		p.Declarations = append(p.Declarations, Declaration{ID: id, Scope: 1, Name: spec.name, Kind: DeclType, Origin: testOrigin()}, Declaration{ID: id + 1, Scope: 1, Name: "new", Kind: DeclFunction, OwnerType: id, Origin: testOrigin()})
		p.Types = append(p.Types, Type{ID: tid, Name: spec.name, Kind: TypeNominal, Declaration: id, HomeModule: 1, Origin: testOrigin()})
		p.Functions = append(p.Functions, Function{ID: fid, Declaration: id + 1, Parameters: []FunctionParameter{{Storage: spec.storage}}, Result: tid, Storage: spec.storage, Effect: EffectPure, Origin: testOrigin()})
		p.Scopes[1].Entries = append(p.Scopes[1].Entries, ScopeEntry{Name: spec.name, Declaration: id})
		addNumericDefaultAlias(&p, spec.alias, spec.name, DeclID(30+i), tid)
	}
	p.LiteralDefaults = LiteralDefaults{Int: 20, IntConstructor: 1, Float: 22, FloatConstructor: 2}
	p.compileParsedModules(map[ModuleID]*ast.Module{1: mod})
	if len(p.Diagnostics) != 0 {
		t.Fatalf("diagnostics: %#v", p.Diagnostics)
	}
	for _, tc := range []struct {
		name         string
		file         FileID
		literals     []string
		kinds        []LiteralKind
		types        []TypeID
		constructors []FunctionID
		values       []string
	}{
		{"Foo", 1, []string{"7", "1.25"}, []LiteralKind{LiteralInteger, LiteralFloat}, []TypeID{20, 22}, []FunctionID{1, 2}, []string{"", ""}},
		{"Bar", 2, []string{`"hello\nworld"`, "2.5"}, []LiteralKind{LiteralString, LiteralFloat}, []TypeID{24, 22}, []FunctionID{3, 2}, []string{"hello\nworld", ""}},
	} {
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
			t.Fatalf("missing %s defaults: %#v", tc.name, typ)
		}
		ctor, ok := p.functionByDeclaration(typ.DefaultConstructor)
		if !ok || len(ctor.Parameters) != len(tc.literals) {
			t.Fatalf("missing constructor: %#v", typ)
		}
		for i, literal := range tc.literals {
			d, ok := p.Defaults.Find(typ.ElementDefaults[i])
			if !ok || ctor.Parameters[i].Default != d.ID || typ.Elements[i] != tc.types[i] {
				t.Fatalf("wrong default: %#v", d)
			}
			e, ok := p.Expressions.Find(d.Expression)
			start := strings.Index(texts[int(tc.file)-1], literal)
			if !ok || e.Literal != tc.kinds[i] || e.LiteralText != literal || e.LiteralValue != tc.values[i] || e.ResolvedType != tc.types[i] || e.Constructor != tc.constructors[i] || e.Adaptation != AdaptLiteral || e.Origin.Primary.File != tc.file || int(e.Origin.Primary.Start) != start || int(e.Origin.Primary.End) != start+len(literal) {
				t.Fatalf("wrong %s[%d] expression: %#v", tc.name, i, e)
			}
		}
	}
	if !p.Valid() {
		t.Fatalf("invalid index: %s", p.Dump())
	}
}

func TestParsedModuleMissingLiteralDefaultTypes(t *testing.T) {
	for _, tc := range []struct{ name, literal, message string }{{"float", "1.25", "float field default requires a visible Float type"}, {"string", `"hello"`, "string field default requires a visible String type"}} {
		t.Run(tc.name, func(t *testing.T) {
			text := "Foo = type(value: " + tc.literal + ")\n"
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
			if len(invalid) != 0 || len(p.Diagnostics) != 1 || p.Diagnostics[0].Code != "TYPE_DEFAULT_TYPE_NOT_FOUND" || p.Diagnostics[0].Message != tc.message {
				t.Fatalf("invalid=%v diagnostics=%#v", invalid, p.Diagnostics)
			}
			span := p.Diagnostics[0].Origin.Primary
			start := strings.Index(text, tc.literal)
			if span.File != 1 || int(span.Start) != start || int(span.End) != start+len(tc.literal) {
				t.Fatalf("wrong origin: %#v", span)
			}
			p.Diagnostics = nil
			if p.Dump() != before.Dump() {
				t.Fatal("failed batch changed index")
			}
		})
	}
}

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
