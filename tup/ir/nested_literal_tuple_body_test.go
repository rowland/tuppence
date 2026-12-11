package ir

import (
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

func buildNestedLiteralTupleFunctions(t *testing.T) (IndexedProgram, DiagnosticReport) {
	t.Helper()
	const text = "Int = Word\nwrap = fn() ((Int, Int), Int) { ((1, 2), 3) }\n"
	src := source.NewSource([]byte(text), "main.tup")
	module, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	parsed := map[ModuleID]*ast.Module{1: module}
	sources := map[FileID]*source.Source{1: src}
	p, invalid := BuildIndexedProgram([]string{"main.tup"}, CompilationTarget{
		OS: "linux", Architecture: "amd64", PrimaryPath: "main",
	}, PrologConfig{})
	if len(invalid) != 0 {
		t.Fatal(invalid)
	}
	mainID := p.PrimaryModule
	scopeID := ScopeID(mainID)
	mainMod, ok := p.Modules.Find(mainID)
	if !ok {
		t.Fatal("main module missing")
	}
	origin := mainMod.Origin
	wordDecl := DeclID(100)
	newDecl := DeclID(101)
	wordType := TypeID(100)
	newFn := FunctionID(100)
	p.Declarations = append(p.Declarations,
		Declaration{ID: wordDecl, Scope: scopeID, Name: "Word", Kind: DeclType, Exported: true, Origin: origin},
		Declaration{ID: newDecl, Scope: scopeID, Name: "new", Kind: DeclFunction, OwnerType: wordDecl, Origin: origin},
	)
	p.Types = append(p.Types, Type{ID: wordType, Name: "Word", Kind: TypeNominal, Declaration: wordDecl, HomeModule: mainID, Origin: origin})
	p.Functions = append(p.Functions, Function{
		ID: newFn, Declaration: newDecl, Parameters: []FunctionParameter{{Storage: StorageI8}},
		Result: wordType, Storage: StorageI8, Effect: EffectPure, Origin: origin,
	})
	for i := range p.Scopes {
		if p.Scopes[i].ID == scopeID {
			p.Scopes[i].Entries = append(p.Scopes[i].Entries,
				ScopeEntry{Name: "Word", Declaration: wordDecl},
				ScopeEntry{Name: "new", Declaration: newDecl},
			)
		}
	}
	p.LiteralDefaults = LiteralDefaults{Int: wordType, IntConstructor: newFn}
	p.compileParsedModules(parsed)
	return p, p.DiagnosticReport(sources)
}

func TestNestedLiteralTupleBodyLowers(t *testing.T) {
	p, report := buildNestedLiteralTupleFunctions(t)
	fn, ok := functionByName(p, "wrap")
	if len(report.Diagnostics) != 0 || !ok || fn.BodyTuple == nil || len(p.Expressions) != 3 || !p.Valid() {
		t.Fatalf("nested literal tuple body was not lowered: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
	result, found := p.Types.Find(fn.Result)
	if !found || result.Kind != TypeTuple || len(result.Elements) != 2 {
		t.Fatalf("result = %#v", result)
	}
	innerResult, innerOK := p.Types.Find(result.Elements[0])
	intSlot := result.Elements[1]
	if !innerOK || innerResult.Kind != TypeTuple || len(innerResult.Elements) != 2 || innerResult.Elements[0] != intSlot || innerResult.Elements[1] != intSlot {
		t.Fatalf("inner result = %#v intSlot=%v", innerResult, intSlot)
	}
	if fn.BodyTuple.Nested == nil || fn.BodyTuple.Nested[0] == nil || fn.BodyTuple.Nested[1] != nil {
		t.Fatalf("outer nested slots = %#v", fn.BodyTuple.Nested)
	}
	inner := fn.BodyTuple.Nested[0]
	if len(inner.Members) != 2 || inner.Nested != nil {
		t.Fatalf("inner body = %#v", inner)
	}
	if fn.BodyTuple.Members[0].Valid() || !fn.BodyTuple.Members[1].Valid() {
		t.Fatalf("outer member expr ids = %#v", fn.BodyTuple.Members)
	}
	for i, id := range inner.Members {
		expr, found := p.Expressions.Find(id)
		if !found || !expr.Literal.Valid() || expr.Literal != LiteralInteger {
			t.Fatalf("inner[%d] expr = %#v", i, expr)
		}
	}
	outerThird, _ := p.Expressions.Find(fn.BodyTuple.Members[1])
	if outerThird.LiteralText != "3" {
		t.Fatalf("third literal = %#v", outerThird)
	}
}

func TestParsedStructuredTupleBodyReference(t *testing.T) {
	src := source.NewSource([]byte("Int: type ()\nwrap = fn() ((Int, Int), Int) { ((1, 2), 3) }\n"), "main.tup")
	module, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	fn := module.TopLevelItems[1].(*ast.FunctionDeclaration)
	files := SourceFileTable{{ID: 1, Path: "main.tup", Module: ModuleFileName{ModuleName: "main"}}}
	owner := parsedFunctionOriginNode(fn, files)
	body, ok := parsedStructuredPositionalTupleBodyReference(fn, owner, files)
	if !ok || body.structured == nil || len(body.structured.members) != 2 {
		t.Fatalf("parse = %v %#v owner=%#v", ok, body, owner)
	}
}
