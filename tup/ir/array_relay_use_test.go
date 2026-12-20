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
