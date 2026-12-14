package compiler

import (
	"os"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ir"
)

func TestEmptyExport(t *testing.T) {
	src, err := os.ReadFile("../../lib/core-nil.tup")
	if err != nil {
		t.Fatal(err)
	}
	g, err := Load(fixture(t, map[string]string{"app.tup": `get = fn() Nil { nil }`, "app-nil.tup": string(src)}))
	if err != nil {
		t.Fatal(err)
	}
	p, d, err := g.Check()
	if err != nil || len(d.Diagnostics) != 0 || !p.Valid() {
		t.Fatal(err, d.Formatted, p.Dump())
	}
	if !strings.Contains(p.Dump(), "empty_constructor=") {
		t.Fatal(p.Dump())
	}
	for _, fn := range p.Functions {
		if fn.BodyReference.Valid() {
			plan, ok := p.PlanTruthTest(fn.Result)
			if ok && plan.Mode == ir.TruthFalse {
				return
			}
		}
	}
	t.Fatal(p.Dump())
}
func TestEmptyConstructorIdentity(t *testing.T) {
	p, d := checkSource(t, `unit: Alias()
Alias = Unit
Unit = type()`)
	if len(d.Diagnostics) != 0 || !p.Valid() {
		t.Fatal(d.Formatted, p.Dump())
	}
	for _, decl := range p.Declarations {
		if decl.Name != "unit" {
			continue
		}
		c := decl.EmptyConstructor
		if c == nil {
			t.Fatal(decl)
		}
		typ, ok := p.Types.Find(c.Result)
		if !ok || typ.DefaultConstructor != c.Constructor || c.Name != "Alias" {
			t.Fatal(c)
		}
		original := *c
		for _, mutate := range []func(){func() { c.Result++ }, func() { c.Constructor++ }, func() { c.Name = "Word" }, func() { c.Origin = decl.Origin }} {
			mutate()
			if p.Valid() {
				t.Fatal("accepted corrupted initializer", c)
			}
			*c = original
		}
		return
	}
	t.Fatal("missing unit")
}
func TestUnsupportedConstructorExports(t *testing.T) {
	for _, rhs := range []string{"Missing()", "Box()", "Unit(1)", "Unit(x: 1)", "Unit[Word]()"} {
		_, d := checkSource(t, "Unit = type()\nBox = type(Word)\nvalue: "+rhs)
		if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "EXPORTED_VALUE_INITIALIZER_UNSUPPORTED" {
			t.Fatal(rhs, d.Formatted)
		}
	}
}
