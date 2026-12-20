package ir

import (
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/tok"
)

func TestArrayShiftCheckedOperands(t *testing.T) {
	const pre = `Int = type(internal.I64)
Byte = type(internal.U8)
shl = fn(xs: []Byte, x: Byte) []Byte { internal.append(xs, x) }
shr = fn(xs: []Byte, x: Byte) []Byte { internal.prepend(xs, x) }
take = fn(items: []Byte) Byte { 0 }
sample = fn(b: Byte, c: Byte) Byte {
 spare = array(Byte, 2)
 acc = array(Byte, 1)
 `
	for _, tc := range []struct{ name, body, op, other string }{
		{"bound", "out = acc << b\n take(out)", "shl", "shr"},
		{"alias", "alias = acc\n take((alias) >> (b))", "shr", "shl"},
		{"inline", "take((array(Byte, 1)) << (b))", "shl", "shr"},
		{"comment", "take(((acc)) >> ( # << c )\n b))", "shr", "shl"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := pre + tc.body + "\n}\n"
			p, report := buildSelectiveFunctions(t, "lib", "", src)
			if !p.Valid() || len(report.Diagnostics) > 0 {
				t.Fatal(report.Formatted)
			}
			var s *ArrayShift
			for _, fn := range p.Functions {
				for _, l := range fn.ArrayLocals {
					if l.Init.Shift != nil {
						s = l.Init.Shift
					}
				}
			}
			for _, call := range p.Calls {
				for _, arg := range call.Arguments {
					if a := arg.Array; a != nil && a.Init != nil && a.Init.Shift != nil {
						s = a.Init.Shift
					}
				}
			}
			provider, ok := functionByName(p, tc.op)
			if !ok || s == nil || s.Callee != provider.ID || s.Result != provider.Result || s.Operator != tc.op || s.Parameter != "b" || s.Slot != 0 {
				t.Fatalf("wrong shift: %+v", s)
			}
			if tc.name != "inline" && s.Source.Local != uint32(strings.Index(src, "array(Byte, 1)")) {
				t.Fatalf("wrong producer: %+v", s.Source)
			}
			saved := *s
			check := func(name string) {
				t.Helper()
				if p.Valid() {
					t.Errorf("accepted changed %s", name)
				}
				*s = saved
			}
			if tc.name != "inline" {
				s.Source.Local = uint32(strings.Index(src, "array(Byte, 2)"))
				check("producer")
			}
			s.Left.End++
			check("left end")
			s.Callee = 0
			check("missing callee")
			s.Operator = tc.other
			check("operator")
			s.Parameter, s.Slot = "c", 1
			check("parameter and slot")
			s.Right.Start--
			s.Right.End--
			check("right position")
		})
	}
}

func TestArrayShiftSourceTokens(t *testing.T) {
	const src = "(acc) << (b)"
	tokens, err := tok.Tokenize([]byte(src), "main.tup")
	if err != nil {
		t.Fatal(err)
	}
	e, _, err := parse.Expression(tokens)
	if err != nil {
		t.Fatal(err)
	}
	n := e.(*ast.MulDivExpression)
	at := Span{File: 1, End: uint32(len(src))}
	s := ArrayShift{Left: Span{1, 1, 4}, Right: Span{1, 10, 11}, Operator: "shl", Parameter: "b"}
	if !s.captureGrouping(n, at) {
		t.Fatal("rejected original source")
	}
	for _, bad := range []string{"(alt) << (b)", "(acc) >> (b)", "(acc) << (c)", "(acc  << (b)", "(acc) <<  b)", "(acc) #< (b)", "(acc) <<+(b)"} {
		copy(n.Source.Contents, bad)
		if s.captureGrouping(n, at) {
			t.Errorf("accepted stale source %q", bad)
		}
	}
}
