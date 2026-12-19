package ir

import "testing"

func TestRuntimeInfixExcludesConstantsAndCheckedOperators(t *testing.T) {
	p, r := buildSelectiveFunctions(t, "lib", `Word: type(internal.I64)`, `Int = type(internal.I64)
mul = fn(a: Int, b: Int) Int { a }
div = fn(a: Int, b: Int) Int { b }
constant = fn() Int { 6 * 7 }
template = fn() Int {
 n = 9
 n / 0
}
checked = fn(a: Int, b: Int) Int { a ?* b }`)
	// The local div overload cannot make a zero constant divisor valid.
	if !p.Valid() || len(p.Calls) != 0 || len(r.Diagnostics) != 1 || r.Diagnostics[0].Code != "INTEGER_DIVISION_BY_ZERO" {
		t.Fatal(p.Dump())
	}
}
