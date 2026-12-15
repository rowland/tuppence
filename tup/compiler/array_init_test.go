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
		{"negative", "[]Int", "[1,-2,-9223372036854775808]", ""},
		{"unsigned negative", "[]Tiny", "[1,-2]", "ARRAY_ELEMENT_TYPE"},
		{"boolean", "[]Flag", "[true,false]", ""},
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
func TestArrayInference(t *testing.T) {
	const pre = `Byte = type(internal.U8)
String = type([]Byte)
Float = type(internal.F64)
`
	for _, tc := range []struct {
		name, expr, want string
		count            int
	}{
		{"empty", "[]", "ARRAY_ELEMENT_UNKNOWN", 0},
		{"typed empty", "Int[]", "", 1},
		{"explicit wrong", `Int[1,2,"x"]`, "ARRAY_ELEMENT_TYPE", 0},
		{"homogeneous", `[1,2,3]`, "", 1},
		{"mixed", `[1,2,"x"]`, "", 2},
		{"tuple", `[1, "x", 123.456, (foo: "foo", bar: "bar")]`, "", 4},
		{"repeated shapes", `[(foo: 1, bar: 2),(foo: 3, bar: 4),(a: 1, b: 2)]`, "", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, d := checkSource(t, pre+"values = fn() _ { "+tc.expr+" }")
			if tc.want != "" {
				if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != tc.want {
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
				arr, _ := p.Types.Find(fn.Result)
				elem, _ := p.Types.Find(arr.Element)
				if fn.ResultPending || tc.count > 1 && len(elem.Elements) != tc.count {
					t.Fatal(arr, elem)
				}
				return
			}
			t.Fatal("missing inferred result")
		})
	}
}
func TestMixedArrayBinding(t *testing.T) {
	const src = `Byte = type(internal.U8)
String = type([]Byte)
Float = type(internal.F64)
values = fn() _ {
 a = [1, "x", 123.456, (foo: "foo", bar: "bar")]
 a
}`
	p, d := checkSource(t, src)
	if len(d.Diagnostics) != 0 || !p.Valid() {
		t.Fatal(d.Formatted)
	}
	for _, fn := range p.Functions {
		if fn.BodyArray == nil {
			continue
		}
		a := fn.BodyArray
		if len(a.Elements) != 4 || len(a.Elements[3].Fields) != 2 {
			t.Fatal(a)
		}
		for i, name := range []string{"Int", "String", "Float"} {
			decl, _ := p.Declarations.Find(fn.Declaration)
			id, ok := p.ResolveTypeName(decl.Scope, name)
			if !ok || id != a.Elements[i].Type {
				t.Fatal(name, a.Elements[i])
			}
		}
		fields := a.Elements[3].Fields
		if fields[0].Label != "foo" || fields[1].Label != "bar" || fields[1].Text != `"bar"` {
			t.Fatal(fields)
		}
		fields[1].Label = "foo"
		if p.Valid() {
			t.Fatal("accepted invalid tuple label")
		}
		return
	}
	t.Fatal("missing mixed array binding")
}
func TestNestedArrayInit(t *testing.T) {
	for _, tc := range []struct {
		name, target, expr string
		bad                bool
	}{
		{"matrix", "[2][3]Int", "[[1,2,3],[4,5,6]]", false},
		{"fixed rows", "[][2]Int", "[[1,2],[3,4]]", false},
		{"ragged", "[][]Int", "[[],[1,2],[3]]", false},
		{"inferred", "_", "[[1,2],[3]]", false},
		{"fixed row mismatch", "[2][3]Int", "[[1,2,3],[4,5]]", true},
		{"inner mismatch", "[][]Int", `[[1,2],["x"]]`, true},
		{"wrong shape", "[][2]Int", "[[1,2],3]", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, d := checkSource(t, "matrix = fn() "+tc.target+" { "+tc.expr+" }")
			if tc.bad {
				if len(d.Diagnostics) != 1 {
					t.Fatal(d.Formatted)
				}
				return
			}
			if len(d.Diagnostics) != 0 || !p.Valid() || !strings.Contains(p.Dump(), "array_init") {
				t.Fatal(d.Formatted)
			}
		})
	}
}
func TestArrayGenerator(t *testing.T) {
	const pre = `Indices = [8]Int
mul = fn(x: Int, y: Int) Int { internal.mul(x.0,y.0) }
`
	for _, tc := range []struct{ name, result, expr, want string }{
		{"computed literal", "[]Int", "[n, n * 2, n]", ""},
		{"infer computed", "_", "[n, x, n * 2]", ""},
		{"wrong parameter", "[]Int", "[x]", "ARRAY_ELEMENT_TYPE"},
		{"wrong operand", "[]Int", "[n * x]", "ARRAY_ELEMENT_TYPE"},
		{"computed", "[]Int", "array(Int, n) { |i| i * 2 }", ""},
		{"implicit", "_", "array(Int, 8) { it }", ""},
		{"fixed", "Indices", "Indices { it }", ""},
		{"reserve", "[]Int", "array(Int, n)", ""},
		{"negative", "[]Int", "array(Int, -2)", ""},
		{"zero", "[]Int", "array(Int)", ""},
		{"unknown count", "[]Int", "array(Int, unknown)", "ARRAY_CAPACITY_TYPE"},
		{"wrong count", "[]Int", "array(Int, x)", "ARRAY_CAPACITY_TYPE"},
		{"wrong element", "[]Half", "array(Half, n) { it }", "ARRAY_INITIALIZER_TYPE"},
		{"bad index", "[]Int", "array(Int, n) { |i,j| i }", "ARRAY_INITIALIZER_BINDER"},
		{"unknown operand", "[]Int", "array(Int, n) { |i| j * 2 }", "ARRAY_INITIALIZER_TYPE"},
		{"wrong target", "[8]Int", "array(Int, 8) { it }", "ARRAY_TYPE_MISMATCH"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, d := checkSource(t, pre+"items = fn(n: Int, x: Half) "+tc.result+" { "+tc.expr+" }")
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
func TestArrayGeneratorIntegrity(t *testing.T) {
	const input = `mul = fn(x: Int, y: Int) Int { internal.mul(x.0,y.0) }
 evens = fn(n: Int) []Int { array(Int, n) { |i| i * 2 } }`
	graph, err := Load(fixture(t, map[string]string{"app.tup": scalarTypes + input}))
	if err != nil {
		t.Fatal(err)
	}
	p, d, err := graph.Check()
	if err != nil {
		t.Fatal(err)
	}
	q, _, err := graph.Check()
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Diagnostics) != 0 || !p.Valid() {
		t.Fatal(d.Formatted)
	}
	if q.Dump() != p.Dump() {
		t.Error("unstable dump")
	}
	for _, fn := range p.Functions {
		if fn.BodyArray == nil {
			continue
		}
		g := fn.BodyArray.Generator
		if g == nil || len(g.Capacity) != 1 || g.Capacity[0].Parameter != "n" || g.Binder != "i" || len(g.Body) != 3 || !g.Body[0].Index || g.Body[1].Literal.Text != "2" || g.Body[2].Operator != "mul" {
			t.Fatal(g)
		}
		g.Capacity[0].Index = true
		if p.Valid() {
			t.Fatal("accepted index in capacity")
		}
		g.Capacity[0].Index = false
		g.Body[2].Callee = 0
		if p.Valid() {
			t.Fatal("accepted unresolved operator")
		}
		return
	}
	t.Fatal("missing array")
}
