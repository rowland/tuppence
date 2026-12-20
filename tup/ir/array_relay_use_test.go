package ir

import (
	"strings"
	"testing"
)

func TestArrayRelayConcreteUse(t *testing.T) {
	const providers = `put = fn(xs: []Byte, x: Byte) []Byte { xs }
f[a] = fn(xs: []a, x: a) []a { put(xs,x) }
g[t] = fn(xs: []t, x: t) []t { xs.f(x) }
`
	for _, expr := range []string{"f(xs,x)", "xs.f(x)", "g(xs,x)", "xs.g(x)"} {
		for _, elem := range []string{"Byte", "Other"} {
			for _, first := range []bool{false, true} {
				use := strings.ReplaceAll("use = fn(xs: []T, x: T) []T { "+expr+" }\n", "T", elem)
				text := appendTypes + providers + use
				if first {
					text = appendTypes + use + providers
				}
				p, d := buildSelectiveFunctions(t, "lib", "", text)
				if !p.Valid() || elem == "Byte" && len(d.Diagnostics) != 0 || elem == "Other" && (len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "ARRAY_TYPE_MISMATCH") {
					t.Errorf("%s %s first=%t valid=%t %v", expr, elem, first, p.Valid(), d.Formatted)
				}
			}
		}
	}
}

func TestArrayRelayBoundReceiver(t *testing.T) {
	const providers = `String = type(internal.U8)
Int = type(internal.I64)
put = fn(xs: []String, x: String) []String { xs }
f[a] = fn(xs: []a, x: a) []a { put(xs,x) }
`
	const use = `use = fn(xs: []T, x: T) []T {
 ys = xs.f(x)
 ys
}
`
	for _, elem := range []string{"Int", "String"} {
		t.Run(elem, func(t *testing.T) {
			text := providers + strings.ReplaceAll(use, "T", elem)
			p, d := buildSelectiveFunctions(t, "lib", "", text)
			if !p.Valid() || elem == "String" && len(d.Diagnostics) != 0 || elem == "Int" && (len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "ARRAY_TYPE_MISMATCH") {
				t.Fatalf("valid=%t diagnostics=%v", p.Valid(), d.Formatted)
			}
			fn, _ := functionByName(p, "use")
			f, _ := functionByName(p, "f")
			for i, c := range p.Calls {
				if c.Name != "f" {
					continue
				}
				if got := p.FindCallCandidates(c); c.Qualifier != "" || c.Receiver != "xs" || len(c.Arguments) != 2 ||
					c.Arguments[0].Type != fn.Parameters[0].Type || c.Arguments[1].Type != fn.Parameters[1].Type || len(got) != 1 || got[0] != f.ID {
					t.Fatalf("qualifier=%q receiver=%q arguments=%d candidates=%v", c.Qualifier, c.Receiver, len(c.Arguments), got)
				}
				if elem == "Int" {
					if d.Diagnostics[0].Origin.Primary != c.Origin.Primary {
						t.Fatal("mismatch not at receiver call")
					}
					put, _ := functionByName(p, "put")
					p.Calls[i].Arguments[0].Type = put.Parameters[0].Type
					if p.Valid() {
						t.Fatal("accepted a different array type for xs")
					}
				}
				return
			}
			t.Fatal("missing call to f")
		})
	}
}

func TestArrayRelayLoopUse(t *testing.T) {
	const providers = `put = fn(xs: []Int, x: Int) []Int { xs }
f[a] = fn(xs: []a, x: a) []a { put(xs,x) }
`
	for _, expr := range []string{"f(out,b)", "out.f(b)"} {
		for _, first := range []bool{false, true} {
			use := strings.Replace(guardedMixedLoop, "out << b", expr, 1)
			text := loopIndexTypes + providers + use
			if first {
				text = loopIndexTypes + use + "\n" + providers
			}
			p, d := buildSelectiveFunctions(t, "lib", "", text)
			fn, _ := functionByName(p, "count")
			if !p.Valid() || fn.loop != nil || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "ARRAY_SHIFT_MISMATCH" {
				t.Errorf("%s first=%t valid=%t loop=%t %v", expr, first, p.Valid(), fn.loop != nil, d.Formatted)
			}
		}
	}
}
