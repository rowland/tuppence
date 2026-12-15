package compiler

import (
	"strings"
	"testing"
)

func TestBoundedCarriedLoop(t *testing.T) {
	const src = `Bool = Flag
Byte = type(internal.U8)
Digits[a] = contract(
 eq?[a] = fn(a,a) Bool
 div[a] = fn(a,Int) a
)
reduce[t: Digits] = fn(x: t, base: Int) t {
 _, result = for acc, n = (array(Byte, base), x); n != x {
    next = n / base
    (acc, next)
 }
 result
}`
	for _, tc := range []struct {
		name, old, new string
		valid          bool
	}{
		{"body step", "", "", true},
		{"header step", "n != x {\n    next = n / base\n    (acc, next)\n }", "n != x; (acc, n / base) {}", true},
		{"single carried", "_, result = for acc, n = (array(Byte, base), x); n != x {\n    next = n / base\n    (acc, next)", "result = for n = x; n != x {\n    n / base", true},
		{"header cannot see body locals", "n != x {\n    next = n / base\n    (acc, next)", "n != x; (acc, next) {\n    next = n / base", false},
		{"wrong condition", "n != x", "base", false},
		{"missing equality", "eq?[a]", "gt?[a]", false},
		{"wrong capacity", "Byte, base", "Byte, x", false},
		{"unknown element", "Byte, base", "Other, base", false},
		{"initializer sees loop local", "base), x)", "base), n)", false},
		{"duplicate carried name", "acc, n =", "n, n =", false},
		{"step arity", "(acc, next)", "next", false},
		{"step order", "(acc, next)", "(next, acc)", false},
		{"discarded slot still checked", "(acc, next)", "(x, next)", false},
		{"wrong element", "(acc, next)", "(array(Int, base), next)", false},
		{"result arity", "_, result =", "_, _, result =", false},
		{"duplicate result", "_, result =", "result, result =", false},
		{"loop name escapes", "\n result\n}", "\n n\n}", false},
		{"local escapes", "\n result\n}", "\n next\n}", false},
		{"missing step", "(acc, next)", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := strings.Replace(src, tc.old, tc.new, 1)
			if tc.old != "" && s == src {
				t.Fatal("fixture did not change")
			}
			p, d := checkSource(t, s)
			if tc.valid {
				if len(d.Diagnostics) != 0 || !p.Valid() {
					t.Fatal(d.Formatted)
				}
				return
			}
			if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "GENERIC_CONTRACT_BODY_UNSUPPORTED" || len(p.Functions) != 0 {
				t.Fatal(d.Formatted)
			}
		})
	}
}
