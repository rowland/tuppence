package compiler

import (
	"os"
	"strings"
	"testing"
)

// Exercise the actual formatter prefix without claiming to check the loop.
func TestFormatIntGuards(t *testing.T) {
	data, err := os.ReadFile("../../lib/core-numeric.tup")
	if err != nil {
		t.Fatal(err)
	}
	contracts, _, ok := strings.Cut(string(data), "sqr[")
	if !ok {
		t.Fatal("missing contracts")
	}
	_, body, ok := strings.Cut(string(data), "format_int[")
	if !ok {
		t.Fatal("missing formatter")
	}
	prefix, _, ok := strings.Cut(body, "    max_chars =")
	if !ok {
		t.Fatal("missing prefix boundary")
	}
	src := `Bool = Flag
Byte = type(internal.U8)
String = type([]Byte)
` + contracts + "format_int[" + prefix + `    digits
}
lt? = fn(x: Int, y: Int) Bool { internal.lt?(x.0,y.0) }
gt? = fn(x: Int, y: Int) Bool { internal.gt?(x.0,y.0) }`
	p, d := checkSource(t, src)
	if len(d.Diagnostics) != 0 || !p.Valid() {
		t.Fatal(d.Formatted)
	}
	found := false
	for _, f := range p.Functions {
		decl, _ := p.Declarations.Find(f.Declaration)
		if decl.Name == "format_int" && f.Generic && len(f.Requirements) > 0 {
			found = true
		}
	}
	if !found {
		t.Fatal("formatter missing")
	}
	for _, tc := range []struct{ old, new string }{
		{`return "0"`, `return x`}, {`return "invalid base"`, `return base`},
		{"base > 16", "unknown > 16"}, {"base > 16", "base"},
		{"a(0)", "x - base"}, {"x == zero", "x == digits"},
		{"a(0)", "a(1)"},
		{"neg = x < zero", "zero = x < zero"}, {"neg = x < zero", "neg = missing(x)"},
		{"    digits\n}", "    neg\n}"}, {"gt? = fn(x: Int", "other = fn(x: Int"},
		{"new = fn(0) a", "new = fn(1) a"},
		{"eq? = fn(a, a) Bool", "other? = fn(a, a) Bool"},
	} {
		t.Run(tc.new, func(t *testing.T) {
			changed := strings.Replace(src, tc.old, tc.new, 1)
			if changed == src {
				t.Fatal("unchanged", tc.old)
			}
			p, d := checkSource(t, changed)
			for _, fn := range p.Functions {
				if !fn.GeneratedConstructor {
					t.Fatalf("failed batch published function %v", fn)
				}
			}
			want := "GENERIC_CONTRACT_BODY_UNSUPPORTED"
			if tc.new == "a(1)" || tc.new == "new = fn(1) a" {
				want = "GENERIC_CONTRACT_UNCOVERED"
			}
			if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != want || d.Diagnostics[0].Origin.Primary.Start == 0 {
				t.Fatal(d.Formatted, len(p.Functions))
			}
		})
	}
}
func TestGuardedGenericCall(t *testing.T) {
	const src = `Bool = Flag
 Ordered[t] = contract(
 lt? = fn(t,t) Bool
 )
 smaller[t: Ordered] = fn(x: t,y: t) t {
    before = x < y
    if before { return x }
    y
 }
 lt? = fn(x: Word,y: Word) Bool { internal.lt?(x.0,y.0) }
 use = fn(x: Word,y: Word) Word { smaller(x,y) }`
	p, d := checkSource(t, src)
	if len(d.Diagnostics) != 0 || !p.Valid() || len(p.Calls) != 1 || p.Calls[0].Name != "smaller" {
		t.Fatal(d.Formatted, p.Calls)
	}
}
