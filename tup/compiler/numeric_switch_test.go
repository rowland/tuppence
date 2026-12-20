package compiler

import (
	"os"
	"strings"
	"testing"
)

func TestCoreMaxDigits(t *testing.T) {
	data, err := os.ReadFile("../../lib/core-numeric.tup")
	if err != nil {
		t.Fatal(err)
	}
	src, _, ok := strings.Cut(string(data), "# Integer formatting.")
	if !ok {
		t.Fatal("missing formatter boundary")
	}
	// Put concrete providers after the generic declaration to test forward lookup.
	src = "Bool = Flag\n" + src + `
mul = fn(x: Int, y: Int) Int { internal.mul(x.0,y.0) }
 eq? = fn(x: Int, y: Int) Bool { internal.eq?(x.0,y.0) }`
	p, d := checkSource(t, src)
	if len(d.Diagnostics) != 0 || !p.Valid() {
		t.Fatal(d.Formatted)
	}
	found := false
	for _, f := range p.Functions {
		decl, _ := p.Declarations.Find(f.Declaration)
		if decl.Name != "max_digits" {
			continue
		}
		found = true
		if !f.Generic || len(f.Requirements) == 0 || len(f.Parameters) != 2 || f.Parameters[1].Type != f.Result || !f.Parameters[1].Default.Valid() {
			t.Fatal(f)
		}
	}
	if !found {
		t.Fatal("max_digits not published")
	}
	for _, tc := range []struct{ old, new string }{
		{"sizeof(x)", "sizeof(missing)"},
		{"sizeof(x)", "sizeof(x,x)"},
		{"switch base", "switch x"},
		{"10 {3}", "10 {x}"},
		{"10 {3}", "10 {9223372036854775808}"},
		{"else {8}", ""},
		{"mul = fn(x: Int", "other = fn(x: Int"},
		{"eq? = fn(x: Int", "other = fn(x: Int"},
		{"sizeof(x) * 8", "sizeof(x) * x"},
		{"Bool = Flag", "Bool = Flag\nsizeof = fn(x: Int) Bool { false }"},
	} {
		t.Run(tc.old+tc.new, func(t *testing.T) {
			changed := strings.Replace(src, tc.old, tc.new, 1)
			if changed == src {
				t.Fatal("unchanged")
			}
			p, d := checkSource(t, changed)
			if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "GENERIC_CONTRACT_BODY_UNSUPPORTED" || len(p.Functions) != 0 {
				t.Fatal(d.Formatted, len(p.Functions))
			}
		})
	}
}
func TestIntegerSwitchShadowedSizeof(t *testing.T) {
	const src = `Bool = Flag
 Addable[a] = contract(
 add[a] = fn(a,a) a
 )
 choose[t: Addable] = fn(x: t, n: Int) Int {
    switch sizeof(n) + 1 { 1 { n + 1 } else { n - 1 } }
 }
 sizeof = fn(x: Int) Int { x }
 add = fn(x: Int, y: Int) Int { internal.add(x.0,y.0) }
 sub = fn(x: Int, y: Int) Int { internal.sub(x.0,y.0) }
 eq? = fn(x: Int, y: Int) Bool { internal.eq?(x.0,y.0) }`
	p, d := checkSource(t, src)
	if len(d.Diagnostics) != 0 || !p.Valid() {
		t.Fatal(d.Formatted)
	}
	// A late rejection must discard queued bodies for the uninstalled batch.
	p, d = checkSource(t, strings.Replace(src, "sizeof(n)", "sizeof(x)", 1))
	if len(d.Diagnostics) != 1 || len(p.Functions) != 0 {
		t.Fatal(d.Formatted)
	}
}
