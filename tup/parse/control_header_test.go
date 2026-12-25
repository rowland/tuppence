package parse

import (
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
)

func controlTokens(t *testing.T, src string) []tok.Token {
	t.Helper()
	ts, err := tok.Tokenize([]byte(src), "control.tup")
	if err != nil {
		t.Fatal(err)
	}
	return ts
}

func TestControlHeaderOwnership(t *testing.T) {
	for _, head := range []string{
		"f(x)", "x.ready?()", "f[Word](x)", "f(x).g()", "Box(x)", "Box[Word](x)", "array(Word, 2)",
		"try f(x)", "!f(x)", "x == f(x)", "f(x) || g(x)", "x |> f()",
		"(f(x) { |v| v })", "g(f(x) { x })", "a[f(x) { x }]", "(x, f(x) { x })",
		"a.(x: f(x) { x })", "[f(x) { x }]", "array(Word, f(x) { x })", "typeof(f(x) { x })",
		`"\(f(x) { x })"`, "{ f(x) { x } }", "if f(x) { g(x) { x } }",
		"for i in f(x) { g(i) { i } }", "switch f(x) { 1 { g(x) { x } } }",
	} {
		t.Run(head, func(t *testing.T) {
			want, tail, err := Expression(controlTokens(t, head))
			if err != nil || peek(tail).Type != tok.TokEOF {
				t.Fatalf("ordinary expression: %v, rest %v", err, tok.Types(tail))
			}
			for _, prefix := range []string{"if ", "if b { x } else if "} {
				src := prefix + head + " { y } else { z }"
				v, rest, err := IfExpression(controlTokens(t, src))
				if err != nil || peek(rest).Type != tok.TokEOF {
					t.Errorf("%s: %v, rest %v", src, err, tok.Types(rest))
					continue
				}
				i := len(v.Conditions) - 1
				if !v.HasElse || v.Conditions[i].String() != want.String() || v.Blocks[i].Body.Expression.String() != "y" || int(v.Blocks[i].StartOffset) != len(prefix)+len(head)+1 {
					t.Error(src, v)
				}
			}
		})
	}
}

func TestControlHeaderFirstBlock(t *testing.T) {
	for _, prefix := range []string{"if ", "switch ", "for i in ", "inline for i in "} {
		if prefix == "switch " { // Both blocks look like case lists.
			sw, r, e := SwitchExpression(controlTokens(t, "switch f(x) { 1 { a } } { 2 { b } }"))
			if e != nil || peek(r).Type != tok.TokOpenBrace || sw.Expression.(*ast.FunctionCall).FunctionBlock != nil || sw.Cases[0].Condition.String() != "1" {
				t.Error(sw, e, tok.Types(r))
			}
		} else {
			v, r, e := Expression(controlTokens(t, prefix+"f(x) { a } { b }"))
			if e != nil || peek(r).Type != tok.TokOpenBrace || r[1].Value() != "b" {
				t.Error(prefix, v, e, tok.Types(r))
			}
		}
		if v, r, e := Expression(controlTokens(t, prefix+"f(x) { |v| v } { 1 { y } }")); e == nil && peek(r).Type == tok.TokEOF {
			t.Error("accepted ungrouped closure", v)
		}
	}
}

func TestControlLoopHeader(t *testing.T) {
	for _, head := range []string{
		"for i = f(x)", "for i = 0; f(i)", "for i = 0; i < f(x)", "for i = 0; f(i); next(i)",
		"for i in f(x)", "for i in (f(x) { |v| v })", "for a = 0; i in f(x); next(a)",
		"inline for i in f(x)", "inline for a = f(x); i in g(x); next(a)",
	} {
		src := head + " { g(x) { |v| v } }"
		expr, r, err := Expression(controlTokens(t, src))
		if err != nil || peek(r).Type != tok.TokEOF {
			t.Error(src, err, tok.Types(r))
			continue
		}
		var b *ast.ForBlock
		switch v := expr.(type) {
		case *ast.ForExpression:
			b = v.Block
		case *ast.InlineForExpression:
			b = v.Block
		default:
			t.Fatalf("%s: %T", src, v)
		}
		if int(b.StartOffset) != len(head)+1 || b.Expression.(*ast.FunctionCall).FunctionBlock == nil {
			t.Error(src, b)
		}
	}
}

func TestControlHeaderMemo(t *testing.T) {
	ts := controlTokens(t, "if f(x) { y }")
	ctx := parserContext{expressions: make(map[rangeKey]expressionResult)}
	for range 2 {
		v, r, e := ctx.Expression(ts[1:])
		if e != nil || peek(r).Type != tok.TokEOF || v.(*ast.FunctionCall).FunctionBlock == nil {
			t.Fatal(v, e, tok.Types(r))
		}
		cond, r, e := ctx.IfExpression(ts)
		if e != nil || peek(r).Type != tok.TokEOF || cond.Conditions[0].(*ast.FunctionCall).FunctionBlock != nil {
			t.Fatal(cond, e, tok.Types(r))
		}
	}
}

func TestControlHeaderMalformed(t *testing.T) {
	for _, src := range []string{"if f(x)", "if f(x) {", "if f(x) { x } else if g(x)", strings.Repeat("if ", 48) + "f(x) { |v| v }" + strings.Repeat(" { y }", 48)} {
		if v, r, e := IfExpression(controlTokens(t, src)); e == nil || v != nil {
			t.Error(src, v, tok.Types(r))
		}
	}
}
