package compiler

import (
	"strings"
	"testing"
)

func TestArrayElementContext(t *testing.T) {
	const pre = `Int8 = type(internal.I8)
Int16 = type(internal.I16)
Float = type(internal.F64)
Int8or16 = Int8 | Int16
Reverse = Int16 | Int8
Wide = Int16 | Word
Real = Half | Float
Other = type(internal.I16)
Peers = Int16 | Other
Big = type(internal.F32)
Floats = Big | Float
`
	for _, tc := range []struct{ name, result, body, types, code string }{
		{"no context", "_", "[x,1,2]", "Int16 Int Int", ""},
		{"sibling last", "_", "[1,2,x]", "Int Int Int16", ""},
		{"concrete", "[]Int16", "[x,1,2]", "Int16 Int16 Int16", ""},
		{"concrete overflow", "[]Int16", "[65536]", "", "ARRAY_ELEMENT_TYPE"},
		{"unique", "[]Int8or16", "[x,256,-129]", "Int16 Int16 Int16", ""},
		{"ambiguous", "[]Int8or16", "[x,1]", "", "ARRAY_ELEMENT_AMBIGUOUS"},
		{"reversed", "[]Reverse", "[1,x]", "", "ARRAY_ELEMENT_AMBIGUOUS"},
		{"outside union", "[]Int8or16", "[x,65536]", "", "ARRAY_ELEMENT_TYPE"},
		{"default included", "[]Wide", "[x,1]", "Int16 Int", ""},
		{"same storage", "[]Peers", "[256]", "", "ARRAY_ELEMENT_AMBIGUOUS"},
		{"big default", "_", "[18446744073709551616]", "Float", ""},
		{"big union", "[]Floats", "[18446744073709551616]", "Float", ""},
		{"float default", "[]Real", "[1.25]", "Float", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, d := checkSource(t, pre+"example = fn(x: Int16) "+tc.result+" { "+tc.body+" }")
			if tc.code != "" {
				if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != tc.code {
					t.Fatal(d.Formatted)
				}
				return
			}
			if len(d.Diagnostics) != 0 || !p.Valid() {
				t.Fatal(d.Formatted)
			}
			for _, fn := range p.Functions {
				if fn.BodyArray == nil {
					continue
				}
				decl, _ := p.Declarations.Find(fn.Declaration)
				want := strings.Fields(tc.types)
				if len(want) != len(fn.BodyArray.Elements) {
					t.Fatal(fn.BodyArray)
				}
				for i, e := range fn.BodyArray.Elements {
					id, ok := p.ResolveTypeName(decl.Scope, want[i])
					if !ok || id != e.Type {
						t.Fatal(i, want[i], e)
					}
				}
				return
			}
			t.Fatal("missing array")
		})
	}
}
func TestArrayUnionRejectsNondefaultEvidence(t *testing.T) {
	p, d := checkSource(t, `Small = type(internal.I16)
Choice = Small | Word
small = fn() []Small { [1] }
wide = fn() []Choice { [1] }`)
	if len(d.Diagnostics) != 0 || !p.Valid() {
		t.Fatal(d.Formatted)
	}
	var small, wide int = -1, -1
	for i, fn := range p.Functions {
		decl, _ := p.Declarations.Find(fn.Declaration)
		switch decl.Name {
		case "small":
			small = i
		case "wide":
			wide = i
		}
	}
	if small < 0 || wide < 0 {
		t.Fatal("missing functions")
	}
	src := p.Functions[small].BodyArray.Elements[0]
	dst := &p.Functions[wide].BodyArray.Elements[0]
	dst.Type, dst.Constructor = src.Type, src.Constructor
	if p.Valid() {
		t.Fatal("accepted a valid constructor for the wrong alternative")
	}
}
