package compiler

import (
	"strings"
	"testing"
)

func TestBoundedHelperCall(t *testing.T) {
	const src = `Bool = Flag
Scale[a] = contract(
 div[a] = fn(a, Int) a
 checked_div[a] = fn(a, Int) !a
)
Extended[b] = Scale[b] | contract(
 lt?[b] = fn(b, b) Bool
)
size[t: Extended] = fn(x: t, n: Int) Int {
 neg = x < x
 result = width(x, n) + if neg { 1 } else { 0 }
 result
}
width[u: Scale] = fn(value: u, radix: Int) Int { radix }
add = fn(x: Int, y: Int) Int { internal.add(x.0,y.0) }`
	for _, tc := range []struct {
		name, old, new string
		valid          bool
	}{
		{"forward call", "", "", true},
		{"default parameter", "radix: Int", "radix: 10", true},
		{"local argument", "neg = x < x", "copy = x\n neg = copy < x", true},
		{"else if", "else { 0 }", "else if neg { 2 } else { 0 }", true},
		{"wrong fallibility", "Scale[b] | contract(", "contract(\n div[b] = fn(b, Int) b\n checked_div[b] = fn(b, Int) b", false},
		{"wrong parameter order", "Scale[b] | contract(", "contract(\n div[b] = fn(Int, b) b\n checked_div[b] = fn(b, Int) !b", false},
		{"wrong position", "width(x, n)", "width(n, x)", false},
		{"missing argument", "width(x, n)", "width(x)", false},
		{"missing operation", "Scale[b] | ", "", false},
		{"shadowed helper", "neg = x < x", "width = n\n neg = x < x", false},
		{"different branches", "else { 0 }", "else { x }", false},
		{"missing else", " else { 0 }", "", false},
		{"nonboolean", "if neg", "if n", false},
		{"unresolved branch", "else { 0 }", "else { unknown }", false},
		{"wrong result", "Int { radix }", "u { value }", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := strings.Replace(src, tc.old, tc.new, 1)
			if tc.name == "default parameter" {
				source = strings.Replace(source, "width(x, n)", "width(x)", 1)
			}
			if tc.name == "local argument" {
				source = strings.Replace(source, "width(x, n)", "width(copy, n)", 1)
			}
			p, d := checkSource(t, source)
			if tc.valid {
				if len(d.Diagnostics) != 0 || !p.Valid() {
					t.Fatal(d.Formatted, p.Calls)
				}
				if len(p.Calls) != 0 {
					t.Fatal("open arguments leaked into concrete calls", p.Calls)
				}
				var found bool
				for _, fn := range p.Functions {
					decl, _ := p.Declarations.Find(fn.Declaration)
					if decl.Name != "size" {
						continue
					}
					if len(fn.OpenCalls) != 1 {
						t.Fatal(fn.OpenCalls)
					}
					edge := &fn.OpenCalls[0]
					target, ok := p.Functions.Find(edge.Callee)
					if !ok || edge.Name != "width" || edge.Result != fn.Result || edge.TypeArgument != fn.Parameters[0].Type || edge.Arguments[0] != edge.TypeArgument || target.Parameters[0].Type == edge.TypeArgument {
						t.Fatal(edge)
					}
					edge.Result = edge.TypeArgument
					if p.Valid() {
						t.Fatal("accepted wrong result")
					}
					edge.Result = fn.Result
					edge.TypeArgument = target.Parameters[0].Type
					if p.Valid() {
						t.Fatal("accepted foreign binder")
					}
					found = true
				}
				if !found {
					t.Fatal("missing owner")
				}
				return
			}
			if len(d.Diagnostics) != 1 || len(p.Functions) != 0 || !strings.Contains(d.Formatted[0], "result") {
				t.Fatal(d.Formatted, len(p.Functions))
			}
		})
	}
}
