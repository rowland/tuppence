package ir

import (
	"testing"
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
	if barCtorDecl.Name != "new" || bazCtorDecl.Name != "left_right_new" {
		t.Fatalf("constructor names = %q %q", barCtorDecl.Name, bazCtorDecl.Name)
	}
	if barCtor.Declaration != barResult.DefaultConstructor || bazCtor.Declaration != bazResult.DefaultConstructor {
		t.Fatalf("default constructor mismatch: bar=%#x baz=%#x", barResult.DefaultConstructor, bazResult.DefaultConstructor)
	}
}
