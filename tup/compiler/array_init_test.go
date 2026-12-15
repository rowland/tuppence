package compiler

import (
	"strings"
	"testing"
)

func TestArrayResult(t *testing.T) {
	const pre = `Tiny = type(internal.U8)
String = type([]Tiny)
Colors = [3]String
`
	for _, tc := range []struct{ name, result, expr, want string }{
		{"typed", "[]Int", "Int[4,9,27001]", ""},
		{"context", "[]Tiny", "[0,255]", ""},
		{"empty", "[]Int", "[]", ""},
		{"fixed", "[3]Int", "[3]Int[2,1,2]", ""},
		{"fill", "[3]Int", "[3]Int[0]", ""},
		{"alias", "Colors", `Colors["red","green","blue"]`, ""},
		{"count", "[3]Int", "[1,2]", "ARRAY_LENGTH_MISMATCH"},
		{"mismatch", "[]Int", `Int[1,2,"x"]`, "ARRAY_ELEMENT_TYPE"},
		{"range", "[]Tiny", "[256]", "ARRAY_ELEMENT_TYPE"},
		{"wrong target", "[]Int", "Tiny[1]", "ARRAY_TYPE_MISMATCH"},
		{"wrong shape", "[2]Int", "[3]Int[1,2,3]", "ARRAY_TYPE_MISMATCH"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, d := checkSource(t, pre+"make = fn() "+tc.result+" { "+tc.expr+" }")
			if tc.want != "" {
				if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != tc.want {
					t.Fatal(d.Formatted)
				}
				return
			}
			if len(d.Diagnostics) != 0 || !p.Valid() || !strings.Contains(p.Dump(), "array_init") {
				t.Fatal(d.Formatted, "missing or invalid initialization")
			}
		})
	}
}
func TestArrayInitIntegrity(t *testing.T) {
	p, d := checkSource(t, "values = fn() []Int { [4,9,4] }")
	if len(d.Diagnostics) != 0 || !p.Valid() {
		t.Fatal(d.Formatted)
	}
	for _, fn := range p.Functions {
		a := fn.BodyArray
		if a == nil {
			continue
		}
		if len(a.Elements) != 3 || a.Length != 3 || a.Fill || a.Elements[0].Text != "4" || a.Elements[1].Text != "9" || a.Elements[2].Text != "4" || len(p.Calls) != 0 {
			t.Fatal(a)
		}
		a.Length++
		if p.Valid() {
			t.Fatal("accepted wrong length")
		}
		a.Length--
		a.Elements[0], a.Elements[1] = a.Elements[1], a.Elements[0]
		if p.Valid() {
			t.Fatal("accepted reordered source spans", a.Elements)
		}
		a.Elements[0], a.Elements[1] = a.Elements[1], a.Elements[0]
		a.Elements[1].Constructor = 0
		if p.Valid() {
			t.Fatal("accepted missing constructor")
		}
		return
	}
	t.Fatal("no initializer")
}
