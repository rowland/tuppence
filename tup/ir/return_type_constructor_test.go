package ir

import (
	"slices"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

func TestExplicitAndImplicitTupleReturnShareSemanticConstructor(t *testing.T) {
	const library = "left: 1\nright: 2\n"
	const consumer = `Int = Word
Foo = type(left: Int, right: Int)
(left, right) = import("lib")
bar = fn() Foo { (left: left, right: right) }
baz = fn() (left: Int, right: Int) { (left: left, right: right) }
`
	p, report := buildSelectiveWithLiteralDefaults(t, "lib", library, consumer)
	if len(report.Diagnostics) != 0 || !p.Valid() {
		t.Fatalf("build failed: %+v\n%s", report.Diagnostics, p.Dump())
	}
	bar, barOK := functionByName(p, "bar")
	baz, bazOK := functionByName(p, "baz")
	if !barOK || !bazOK || bar.BodyTuple == nil || baz.BodyTuple == nil || !bar.BodyConstructor.Valid() || !baz.BodyConstructor.Valid() {
		t.Fatalf("tuple returns missing constructor link: bar=%#v baz=%#v", bar, baz)
	}
	barResult, _ := p.Types.Find(bar.Result)
	bazResult, _ := p.Types.Find(baz.Result)
	if barResult.Kind != TypeTuple || bazResult.Kind != TypeTuple || len(barResult.Elements) != 2 || len(bazResult.Elements) != 2 {
		t.Fatalf("unexpected result types: %#v %#v", barResult, bazResult)
	}
	barCtor, _ := p.Functions.Find(bar.BodyConstructor)
	bazCtor, _ := p.Functions.Find(baz.BodyConstructor)
	if !barCtor.GeneratedConstructor || !bazCtor.GeneratedConstructor {
		t.Fatalf("constructors should be generated: %#v %#v", barCtor, bazCtor)
	}
	barCtorDecl, _ := p.Declarations.Find(barCtor.Declaration)
	bazCtorDecl, _ := p.Declarations.Find(bazCtor.Declaration)
	if barCtorDecl.Name != "new" || bazCtorDecl.Name != "new" {
		t.Fatalf("constructor names = %q %q", barCtorDecl.Name, bazCtorDecl.Name)
	}
	if barCtor.Declaration != barResult.DefaultConstructor || bazCtor.Declaration != bazResult.DefaultConstructor {
		t.Fatalf("default constructor mismatch: bar=%#x baz=%#x", barResult.DefaultConstructor, bazResult.DefaultConstructor)
	}
	if !bar.BodyCall.Valid() || !baz.BodyCall.Valid() {
		t.Fatalf("tuple returns missing BodyCall: bar=%#x baz=%#x", bar.BodyCall, baz.BodyCall)
	}
	barCall, barCallOK := p.Calls.Find(bar.BodyCall)
	bazCall, bazCallOK := p.Calls.Find(baz.BodyCall)
	if !barCallOK || !bazCallOK {
		t.Fatalf("BodyCall not in call table")
	}
	if barCall.Qualifier != "Foo" || barCall.Name != "new" || bazCall.Name != "new" || bazCall.Qualifier == "" || bazCall.Qualifier[0] != '$' {
		t.Fatalf("call sites = %#v %#v", barCall, bazCall)
	}
	if got := p.FindCallCandidates(barCall); len(got) != 1 || got[0] != bar.BodyConstructor {
		t.Fatalf("bar call candidates = %v want %d", got, bar.BodyConstructor)
	}
	if got := p.FindCallCandidates(bazCall); len(got) != 1 || got[0] != baz.BodyConstructor {
		t.Fatalf("baz call candidates = %v want %d", got, baz.BodyConstructor)
	}
}

func TestNestedTupleReturnLowersConstructorCalls(t *testing.T) {
	p, report := buildNestedLiteralTupleFunctions(t)
	if len(report.Diagnostics) != 0 || !p.Valid() {
		t.Fatalf("build failed: %+v\n%s", report.Diagnostics, p.Dump())
	}
	fn, ok := functionByName(p, "wrap")
	if !ok || fn.BodyTuple == nil || !fn.BodyCall.Valid() || fn.BodyTuple.NestedCall == nil || !fn.BodyTuple.NestedCall[0].Valid() {
		t.Fatalf("nested return missing constructor calls: fn=%#v", fn)
	}
	result, _ := p.Types.Find(fn.Result)
	innerResult, _ := p.Types.Find(result.Elements[0])
	outerCall, _ := p.Calls.Find(fn.BodyCall)
	innerCall, _ := p.Calls.Find(fn.BodyTuple.NestedCall[0])
	if outerCall.Name != "new" || innerCall.Name != "new" || outerCall.Qualifier[0] != '$' || innerCall.Qualifier[0] != '$' {
		t.Fatalf("calls = %#v %#v", outerCall, innerCall)
	}
	innerCtor, _ := p.functionByDeclaration(innerResult.DefaultConstructor)
	if got := p.FindCallCandidates(innerCall); len(got) != 1 || got[0] != innerCtor.ID {
		t.Fatalf("inner call candidates = %v want %d", got, innerCtor.ID)
	}
}

func TestParsedStringTupleReturnBodyReference(t *testing.T) {
	const text = "Int = Word\nString = Text\nText = type(value: String)\nPoint = type(x: Int, y: Int)\n" +
		"strs = fn() Point { (\"a\", \"b\") }\n"
	src := source.NewSource([]byte(text), "main.tup")
	module, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	var fn *ast.FunctionDeclaration
	for _, item := range module.TopLevelItems {
		candidate, ok := item.(*ast.FunctionDeclaration)
		if ok && candidate.LHS != nil && candidate.LHS.Name != nil && candidate.LHS.Name.Name == "strs" {
			fn = candidate
			break
		}
	}
	if fn == nil {
		t.Fatal("missing strs declaration")
	}
	p, invalid := BuildIndexedProgram([]string{"main.tup"}, CompilationTarget{
		OS: "linux", Architecture: "amd64", PrimaryPath: "main",
	}, PrologConfig{})
	if len(invalid) != 0 {
		t.Fatal(invalid)
	}
	owner := parsedFunctionOriginNode(fn, p.SourceFiles)
	if _, ok := parsedPositionalTupleBodyReference(fn, owner, p.SourceFiles); !ok {
		t.Fatalf("expected positional tuple body; owner=%+v files=%+v", owner, p.SourceFiles)
	}
}

func TestDeclaredTypeReturnSelectsConstructorOverload(t *testing.T) {
	const src = `Int = Word
String = Text
Text = type(value: String)
Point = type(x: Int, y: Int)
Point.new[Point, String] = fn(a: String, b: String) Point { Point.new(Int.new(a), Int.new(b)) }
ints = fn() Point { (1, 2) }
strs = fn() Point { ("a", "b") }
`
	p, report := compileNestedLiteralMain(t, src)
	if len(report.Diagnostics) != 0 || !p.Valid() {
		t.Fatalf("build failed: %+v\n%s", report.Diagnostics, p.Dump())
	}
	ints, ok := functionByName(p, "ints")
	strs, strsOK := functionByName(p, "strs")
	if !ok || !strsOK || ints.BodyTuple == nil || strs.BodyTuple == nil || !ints.BodyCall.Valid() || !strs.BodyCall.Valid() {
		t.Fatalf("missing tuple returns or constructor calls: ints=%#v strs=%#v", ints, strs)
	}
	intsCall, _ := p.Calls.Find(ints.BodyCall)
	strsCall, _ := p.Calls.Find(strs.BodyCall)
	if intsCall.Qualifier != "Point" || strsCall.Qualifier != "Point" || intsCall.Name != "new" || strsCall.Name != "new" {
		t.Fatalf("calls = %#v %#v", intsCall, strsCall)
	}
	intsCtor, _ := p.Functions.Find(ints.BodyConstructor)
	strsCtor, _ := p.Functions.Find(strs.BodyConstructor)
	if intsCtor.GeneratedConstructor == strsCtor.GeneratedConstructor {
		t.Fatalf("expected different constructor overloads: %#v %#v", intsCtor, strsCtor)
	}
	if !intsCtor.GeneratedConstructor || strsCtor.GeneratedConstructor {
		t.Fatalf("ints=%#v strs=%#v", intsCtor, strsCtor)
	}
	if want := append([]TypeID{strsCtor.Result}, strsCtor.Parameters[0].Type, strsCtor.Parameters[1].Type); !slices.Equal(strsCtor.OverloadSelectors, want) {
		t.Fatalf("user overload selectors = %v want %v", strsCtor.OverloadSelectors, want)
	}
	if want := append([]TypeID{intsCtor.Result}, intsCtor.Parameters[0].Type, intsCtor.Parameters[1].Type); !slices.Equal(intsCtor.OverloadSelectors, want) {
		t.Fatalf("generated overload selectors = %v want %v", intsCtor.OverloadSelectors, want)
	}
}
