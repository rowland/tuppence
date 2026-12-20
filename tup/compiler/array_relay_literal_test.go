package compiler

import (
	"testing"
)

func TestArrayRelayLiteralSelection(t *testing.T) {
	for _, provider := range []string{"Int", "String"} {
		src := "put = fn(xs: []" + provider + ", x: " + provider + ") []" + provider + " { xs }\nf[a] = fn(xs: []a, x: a) []a { put(xs,x) }\n"
		exprs := []string{"f([1],1)", "f([1],Int(1))", "f([1],x)", "f(xs,1)", "f[Int](xs,1)", "f(x: 1, xs: xs)", "f(xs,x,*)()", "f(x: x,xs: xs,*)()", "f(xs,*)(x)", "f(xs,*)(1)", "f([1],1+2)", "f(*)([1],1+2)", "f([1],1+2,*)()"}
		for i, expr := range exprs {
			src += "use" + string(rune('a'+i)) + " = fn(xs: []Int, x: Int) []Int { " + expr + " }\n"
		}
		src += `partial = fn(xs: []Int, x: Int) Int {
 first = f(xs,*)
 second = f(xs,x,*)
 x
}`
		target := fixture(t, map[string]string{"app.tup": src})
		target.PrologPaths = []string{DefaultProlog}
		target.PrologExclusions = target.PrologPaths
		g, err := Load(target)
		if err != nil {
			t.Fatal(err)
		}
		p, d, err := g.Check()
		if err != nil || !p.Valid() {
			t.Fatal(err, d.Formatted)
		}
		if provider == "Int" {
			if len(d.Diagnostics) != 0 {
				t.Fatal(d.Formatted)
			}
			continue
		}
		if len(d.Diagnostics) != len(exprs) {
			t.Fatalf("expected %d mismatches: %v", len(exprs), d.Formatted)
		}
		for i, diag := range d.Diagnostics {
			at := diag.Origin.Primary
			if diag.Code != "ARRAY_TYPE_MISMATCH" || src[at.Start:at.End] != exprs[i] {
				t.Fatal(d.Formatted)
			}
		}
	}
}
