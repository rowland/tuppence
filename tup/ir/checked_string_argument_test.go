package ir

import (
	"strings"
	"testing"
)

func TestCheckedBodyStringArgumentResolution(t *testing.T) {
	const source = indexProvider + `seed = fn() Int { Int(0) }
pick[Int, String, Int] = fn(data: String, n: Int) Int { n }
pick[Byte, String, Int] = fn(data: String, n: Int) Byte { Byte(0) }
`
	for _, tc := range []struct{ call, code string }{
		{`pick[Int]("A", 2)`, ""},
		{`pick("A", 2)`, "OVERLOAD_CALL_AMBIGUOUS"},
		{`pick[Int]("A", 9223372036854775808)`, "OVERLOAD_CALL_UNRESOLVED"},
	} {
		p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", source+"probe = fn() Int { "+tc.call+" }\n")
		fn, _ := functionByName(p, "probe")
		body := fn.StraightLine
		if !p.Valid() || tc.code == "" && (len(d.Diagnostics) != 0 || body == nil || body.Result != 1) ||
			tc.code != "" && (len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != tc.code || body != nil && len(body.Operations) != 0) {
			t.Errorf("%s: %v body=%+v", tc.call, d.Formatted, body)
		}
	}
}

func TestCheckedBodyStringArgument(t *testing.T) {
	src := strings.Replace(indexProvider, "widen", "int", 1) + parameterReader + `probe = fn(n: Int) Int { read(i: n, text: "a\0β") }
`
	for name, edit := range map[string]func(*CallArgument, *ResolvedCallArgument){
		"decoded": func(a *CallArgument, _ *ResolvedCallArgument) { a.StringLiteral.Value = "" },
		"origin":  func(a *CallArgument, _ *ResolvedCallArgument) { a.StringLiteral.Origin.Primary.Start++ },
		"missing": func(a *CallArgument, b *ResolvedCallArgument) { a.StringLiteral = nil; b.Source.StringLiteral = nil },
		"stale": func(a *CallArgument, _ *ResolvedCallArgument) {
			a.StringLiteral.Text = `"x\0β"`
			a.StringLiteral.Value = "x\x00β"
		},
		"constructor": func(_ *CallArgument, b *ResolvedCallArgument) { b.Constructor = 0 },
		"slot":        func(_ *CallArgument, b *ResolvedCallArgument) { b.Parameter = 1 },
		"numeric":     func(a *CallArgument, _ *ResolvedCallArgument) { a.LiteralNegated = true },
	} {
		t.Run(name, func(t *testing.T) {
			p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
			f, _ := functionByName(p, "probe")
			reader, _ := functionByName(p, "read")
			if !p.Valid() || len(d.Diagnostics) != 0 || f.StraightLine == nil || f.StraightLine.Result != 1 {
				t.Fatalf("%v %+v", d.Formatted, f.StraightLine)
			}
			op := f.StraightLine.Operations[0]
			call, _ := p.Calls.Find(op.Call)
			a, b := &call.Arguments[1], &op.Plan.Arguments[1]
			s := a.StringLiteral
			if op.Plan.Function != reader.ID || op.Plan.Arguments[0].Parameter != 1 || b.Parameter != 0 || b.Adaptation != AdaptLiteral ||
				s == nil || s == b.Source.StringLiteral || s.Text != `"a\0β"` || s.Value != "a\x00β" || s.Origin.Primary != op.Uses[1].Origin {
				t.Fatal(p.Dump())
			}
			edit(a, b)
			if p.Valid() || p.validCheckedBody(f) {
				t.Fatal("accepted forged argument")
			}
		})
	}
}
