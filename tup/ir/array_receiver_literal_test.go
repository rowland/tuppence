package ir

import (
	"strings"
	"testing"
)

func TestParsedCallArrayReceiverContext(t *testing.T) {
	const pre = `Int = type(internal.I64)
Other = type(internal.I32)
pick[Int] = fn(a: []Int) Int { 1 }
pick[Other] = fn(a: [1]Int) Other { 1 }
cat = fn(a: []Int, b: []Int) []Int { a }
use = fn(xs: []Int, x: Int) []Int {
 ys = [x]
`
	for _, rhs := range []string{"x", "[1]", "0", "1+2"} {
		for _, expr := range []string{"xs.cat(b: ys)", "cat(xs,b: ys)", "cat(xs,ys)", "cat(b: ys,a: xs)"} {
			bad := " xs = " + rhs + "\n " + expr
			for i, body := range []string{" pick(ys)\n" + bad, bad + "\n pick(ys)\n xs"} {
				p, d := buildSelectiveFunctions(t, "lib", "", pre+body+"\n}\n")
				fn, _ := functionByName(p, "use")
				if !p.Valid() || len(d.Diagnostics) != 2 || d.Diagnostics[i].Code != "OVERLOAD_CALL_AMBIGUOUS" || d.Diagnostics[1-i].Code != "BODY_BINDING_UNSUPPORTED" || len(p.Calls) != 0 || len(fn.ArrayLocals) != 0 {
					t.Errorf("%s: calls=%d locals=%d %v", body, len(p.Calls), len(fn.ArrayLocals), d.Formatted)
				}
			}
		}
	}
	for _, expr := range []string{"cat(xs,ys)", "xs.cat(ys)", "cat(xs,ys,*)(x)", "xs.cat(ys,*)(x)", "cat(xs,ys,*)", "xs.cat(ys,*)"} {
		prefix := pre
		if strings.Contains(expr, "*") {
			prefix = strings.Replace(pre, "b: []Int)", "b: []Int, n: Int)", 1)
		}
		for _, body := range []string{" pick(ys)\n " + expr, " " + expr + "\n pick(ys)\n xs"} {
			p, d := buildSelectiveFunctions(t, "lib", "", prefix+body+"\n}\n")
			if !p.Valid() || len(d.Diagnostics) != 0 || len(p.Calls) != 2 {
				t.Errorf("%s: calls=%d %v", body, len(p.Calls), d.Formatted)
			}
		}
	}
}
func TestParsedCallMissingReceiverToken(t *testing.T) {
	p, _ := buildSelectiveFunctions(t, "lib", "", "Int = type(internal.I64)\nuse = fn(xs: []Int) []Int { xs }\n")
	fn, _ := functionByName(p, "use")
	if p.recordArrayCall(CallExpr{Receiver: "xs"}, parsedCallSite{}, fn.ID, nil) {
		t.Fatal("accepted missing receiver token")
	}
}
func TestParsedCallArrayReceiverLiteral(t *testing.T) {
	for _, provider := range []string{"cat = fn(a: []Int, b: []Int) []Int { a }", "cat[t] = fn(a: []t, b: []t) []t { a }"} {
		prefix := "Int = type(internal.I64)\n" + provider + "\nuse = fn(xs: []Int"
		for _, tc := range []struct{ expr, extra, receiver, code, at string }{
			{"cat(xs,[1])", "", "", "", ""},
			{"xs.cat([1])", "", "xs", "", ""},
			{`cat(xs,[1,"bad"])`, "", "", "ARRAY_ELEMENT_TYPE", `"bad"`},
			{`xs.cat([1,"bad"])`, "", "xs", "ARRAY_ELEMENT_TYPE", `"bad"`},
			{"cat(xs,[1])", ", cat: Int", "", "PARSED_CALL_LOCAL_UNSUPPORTED", "cat(xs,[1])"},
			{"xs.cat([1])", ", cat: Int", "xs", "PARSED_CALL_LOCAL_UNSUPPORTED", "xs.cat([1])"},
			{"cat = 0\n xs.cat([1])", "", "xs", "PARSED_CALL_LOCAL_UNSUPPORTED", "xs.cat([1])"},
		} {
			t.Run(provider+"/"+tc.expr+tc.extra, func(t *testing.T) {
				text := prefix + tc.extra + ") []Int { " + tc.expr + " }\n"
				p, d := buildSelectiveFunctions(t, "lib", "", text)
				if !p.Valid() {
					t.Fatalf("invalid snapshot: %v", d.Formatted)
				}
				if tc.code != "" {
					if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != tc.code {
						t.Fatalf("want %s, got %v", tc.code, d.Formatted)
					}
					span := d.Diagnostics[0].Origin.Primary
					if text[span.Start:span.End] != tc.at || len(p.Calls) != 0 || len(p.Functions) != 2 {
						t.Fatalf("site=%q calls=%d functions=%d", text[span.Start:span.End], len(p.Calls), len(p.Functions))
					}
					return
				}
				if len(d.Diagnostics) != 0 || len(p.Calls) != 1 {
					t.Fatalf("calls=%d diagnostics=%v", len(p.Calls), d.Formatted)
				}
				use, _ := functionByName(p, "use")
				cat, _ := functionByName(p, "cat")
				c := p.Calls[0]
				if ids := p.FindCallCandidates(c); len(ids) != 1 || ids[0] != cat.ID || c.Qualifier != "" || c.Receiver != tc.receiver ||
					len(c.Arguments) != 2 || c.Arguments[0] != (CallArgument{Type: use.Parameters[0].Type}) || !p.sameArrayShape(c.Arguments[0].Type, c.Arguments[1].Type) {
					t.Fatalf("call=%+v candidates=%v", c, ids)
				}
				a := c.Arguments[1].Array
				if a == nil || a.Owner != use.ID || a.Init == nil || text[a.Init.Origin.Primary.Start:a.Init.Origin.Primary.End] != "[1]" {
					t.Fatalf("literal=%+v", a)
				}
				if tc.receiver != "" {
					if text[c.receiverSpan.Start:c.receiverSpan.End] != "xs" {
						t.Fatal("wrong receiver source")
					}
					p.Calls[0].receiverToken = nil
					if p.Valid() {
						t.Fatal("accepted receiver without token")
					}
				}
			})
		}
	}
}
