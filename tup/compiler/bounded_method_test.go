package compiler

import (
	"strings"
	"testing"
)

func TestBoundedMethodChain(t *testing.T) {
	const src = `Magnitude[a] = contract(
 add[a] = fn(a,a) a
)
Digits[a] = Magnitude[a] | contract(
 mod[a] = fn(a,Int) a
)
digit[t: Digits] = fn(x: t, n: Int) t {
 result = x.mod(n).twice()
 result
}
twice[u: Magnitude] = fn(y: u) u { y + y }
add = fn(x: Half,y: Half) Half { internal.add(x.0,y.0) }
mod = fn(x: Half,n: Int) Half { x }
use = fn(x: Half,n: Int) Half { digit(x,n) }`
	for _, tc := range []struct {
		name, old, new string
		valid          bool
	}{
		{"mixed receiver chain", "", "", true},
		{"local receiver", "result = x.mod(n).twice()", "rem = x.mod(n)\n result = rem.twice()", true},
		{"wrong operand", "x.mod(n)", "x.mod(x)", false},
		{"missing operand", "x.mod(n)", "x.mod()", false},
		{"wrong receiver", "x.mod(n)", "n.mod(x)", false},
		{"missing helper", ".twice()", ".other()", false},
		{"extra operand", ".twice()", ".twice(x)", false},
		{"fallible intermediate", "fn(a,Int) a", "fn(a,Int) !a", false},
		{"wrong intermediate", "fn(a,Int) a", "fn(a,Int) Int", false},
		{"uncovered helper", "Magnitude[a] | ", "", false},
		{"unknown receiver", "x.mod(n)", "other.mod(n)", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, d := checkSource(t, strings.Replace(src, tc.old, tc.new, 1))
			if !tc.valid {
				if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "GENERIC_CONTRACT_BODY_UNSUPPORTED" {
					t.Fatal(d.Formatted)
				}
				return
			}
			if len(d.Diagnostics) != 0 || !p.Valid() || len(p.Calls) != 1 {
				t.Fatal(d.Formatted, p.Calls)
			}
			for _, fn := range p.Functions {
				decl, _ := p.Declarations.Find(fn.Declaration)
				if decl.Name != "digit" {
					continue
				}
				for _, req := range fn.Requirements {
					if req.UFCS != (req.Name == "mod") {
						t.Fatal("incorrect receiver lookup", req.Name)
					}
				}
				if len(fn.OpenCalls) != 2 {
					t.Fatal(fn.OpenCalls)
				}
				inner, outer := fn.OpenCalls[0], fn.OpenCalls[1]
				if inner.Name != "mod" || inner.Callee.Valid() || outer.Name != "twice" || !outer.Callee.Valid() || len(inner.Arguments) != 2 || len(outer.Arguments) != 1 || inner.Result != outer.Arguments[0] || outer.Result != fn.Result {
					t.Fatal(fn.OpenCalls)
				}
				fn.OpenCalls[0].Arguments[1] = fn.Result
				if p.Valid() {
					t.Fatal("accepted wrong method operand")
				}
				return
			}
			t.Fatal("missing digit")
		})
	}
}
