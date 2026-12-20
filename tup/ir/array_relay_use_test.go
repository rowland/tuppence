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

func TestArrayRelayImmediateApplication(t *testing.T) {
	const providers = `String = type(internal.U8)
Int = type(internal.I64)
put = fn(xs: []String, x: String) []String { xs }
f[a] = fn(xs: []a, x: a) []a { put(xs,x) }
`
	const mismatch = "ARRAY_TYPE_MISMATCH"
	const shadow = "PARSED_CALL_LOCAL_UNSUPPORTED"
	for _, tc := range []struct{ body, want string }{
		{"f(xs,*)(x)", mismatch},
		{"xs.f(*)(x)", mismatch},
		{"xs.f(*)(1+2)", mismatch},
		{"xs.f(*)(x+1)", "PARSED_CALL_ARGS_UNSUPPORTED"},
		{"f(xs,*)(x+1)", "PARSED_CALL_ARGS_UNSUPPORTED"},
		{"xs.f(*)", ""},
		{"f(xs,*)(1)", mismatch},
		{"f(xs,*)(1+2)", mismatch},
		{"y = 1\n f(xs,*)(y)", mismatch},
		{"f(xs: xs,*)(x)", mismatch},
		{"f(x: x,*)(xs)", mismatch},
		{"f(x: x,*)([x])", mismatch},
		{"f(x: x,*)(xs: [x])", mismatch},
		{"f(xs: [x],*)(x)", mismatch},
		{"f = x\n f(xs: [x],*)(x)", shadow},
		{"f(xs,*)(x: x)", mismatch},
		{"f(0: xs,*)(x)", mismatch},
		{"f(xs: xs,*)(0: x)", mismatch},
		{"f(xs: xs,*)(xs: xs)", ""},
		{"f(xs,*)(x,*)", ""},
		{"y = 1+2\n f(xs,*)(y)", mismatch},
		{"y = 1\n f(x: y,*)(xs)", mismatch},
		{"f(xs,*)", ""},
		{"f = x\n f(xs,x)", shadow},
		{"f = x\n f(xs,*)(x)", shadow},
	} {
		t.Run(tc.body, func(t *testing.T) {
			text := providers + "use = fn(xs: []Int, x: Int) []Int {\n " + tc.body + "\n}\n"
			p, d := buildSelectiveFunctions(t, "lib", "", text)
			if !p.Valid() || tc.want == "" && len(d.Diagnostics) != 0 || tc.want != "" && (len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != tc.want) {
				t.Fatalf("valid=%t diagnostics=%v, want %s", p.Valid(), d.Formatted, tc.want)
			}
			seen := false
			for _, c := range p.Calls {
				if c.Name == "f" {
					if strings.HasPrefix(tc.body, "xs.") {
						if c.Receiver != "xs" || c.Qualifier != "" {
							t.Fatal("lost curried receiver")
						}
						changed := c
						changed.Curry = false
						if changed.Valid() {
							t.Fatal("accepted erased curry boundary")
						}
					}
					if seen || !c.Curry || len(c.Arguments) != 1 || tc.want == shadow {
						t.Fatalf("unexpected published call: %+v", c)
					}
					seen = true
				}
			}
			if !seen && tc.want != shadow {
				t.Fatal("missing capture")
			}
			if tc.want == mismatch {
				span := d.Diagnostics[0].Origin.Primary
				if got := text[span.Start:span.End]; got != strings.TrimSpace(tc.body[strings.LastIndex(tc.body, "\n")+1:]) {
					t.Errorf("mismatch at %q, want whole application", got)
				}
				valid := strings.ReplaceAll(text, "[]String, x: String) []String", "[]Int, x: Int) []Int")
				p, d := buildSelectiveFunctions(t, "lib", "", valid)
				if !p.Valid() || len(d.Diagnostics) != 0 {
					t.Errorf("matching provider: valid=%t diagnostics=%v", p.Valid(), d.Formatted)
				}
			}
		})
	}
}

func TestArrayRelayCompletedElement(t *testing.T) {
	const prefix = `Int = type(internal.I64)
String = type(internal.U8)
put = fn(xs: []Int, x: Int) []Int { xs }
f[a] = fn(xs: []a, x: a) []a { put(xs,x) }
use = fn(xs: []Int, s: String, x: Int) []Int { `
	for _, expr := range []string{"f(xs,s)", "f(xs,*)(s)", "xs.f(*)(s)", "f(*)(xs,s)", "f(xs,*)(x: s)", "f(x: s,*)(xs)"} {
		text := prefix + expr + " }\n"
		p, d := buildSelectiveFunctions(t, "lib", "", text)
		if !p.Valid() || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "GENERIC_ARRAY_MISMATCH" {
			t.Errorf("%s: %v", expr, d.Formatted)
			continue
		}
		at := d.Diagnostics[0].Origin.Primary
		if text[at.Start:at.End] != expr || len(p.Calls) != 1 || p.Calls[0].Curry != strings.Contains(expr, "*") {
			t.Errorf("%s: span=%v calls=%v", expr, at, p.Calls)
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
