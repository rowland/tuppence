package parse

import (
	"github.com/rowland/tuppence/tup/tok"
	"reflect"
	"strings"

	"github.com/rowland/tuppence/tup/ast"
	"testing"
)

func TestExpressionMemoScopeAndKeys(t *testing.T) {
	tokens, err := tok.Tokenize([]byte("x y"), "memo.tup")
	if err != nil {
		t.Fatal(err)
	}
	backing := make([]tok.Token, len(tokens), len(tokens)+4)
	copy(backing, tokens)
	ctx := &parserContext{expressions: make(map[rangeKey]expressionResult)}
	inputs := [][]tok.Token{backing, backing[:len(backing):len(backing)], backing[:len(backing)-1], append([]tok.Token(nil), backing...)}
	for _, input := range inputs {
		want, wantRest, wantErr := ctx.expressionUncached(input)
		got, rest, err := ctx.Expression(input)
		if err != wantErr || !reflect.DeepEqual(got, want) || !reflect.DeepEqual(rest, wantRest) || len(rest) != len(wantRest) || cap(rest) != cap(wantRest) || (rest == nil) != (wantRest == nil) {
			t.Fatalf("different result for %v", input)
		}
		if cap(rest) > 0 && &rest[:1][0] != &wantRest[:1][0] {
			t.Fatal("remainder backing differs")
		}
		again, rest2, err := ctx.Expression(input)
		if err != nil || got != again || len(rest2) != len(rest) || cap(rest2) != cap(rest) {
			t.Fatal("successful expression not reused exactly")
		}
	}
	keys := map[rangeKey]bool{}
	for _, input := range inputs {
		keys[rangeKey{&input[0], len(input), cap(input), false}] = true
	}
	if len(ctx.expressions) != len(keys) {
		t.Fatalf("entries %d, want %d", len(ctx.expressions), len(keys))
	}
	before := len(ctx.expressions)
	_, _, _ = ctx.Expression(nil)
	if len(ctx.expressions) != before {
		t.Fatal("cached a failure")
	}
	ctx.expressions = nil
	_, _, _ = ctx.Expression(backing)
	if ctx.expressions != nil {
		t.Fatal("scope escaped successful parse")
	}
	_, _, _ = ctx.Expression(nil)
	if ctx.expressions != nil {
		t.Fatal("scope escaped failed parse")
	}
}

func TestExpressionMemoMultilineProvenance(t *testing.T) {
	input := "```\n    \\((x, (y,))) \\(z)\n```"
	tokens, err := tok.Tokenize([]byte(input), "memo.tup")
	if err != nil {
		t.Fatal(err)
	}
	node, rest, err := Expression(tokens)
	if err != nil || len(rest) != 1 || rest[0].Type != tok.TokEOF {
		t.Fatalf("parse: %v %v", rest, err)
	}
	literal, ok := node.(*ast.MultiLineStringLiteral)
	if !ok {
		t.Fatalf("unexpected %T", node)
	}
	var exprs []ast.Expression
	for _, part := range literal.Contents.Parts {
		if interpolation, ok := part.(*ast.Interpolation); ok {
			exprs = append(exprs, interpolation.Expression)
		}
	}
	if len(exprs) != 2 {
		t.Fatalf("interpolations: %d", len(exprs))
	}
	outer, ok := exprs[0].(*ast.TupleLiteral)
	if !ok || len(outer.Members) != 2 {
		t.Fatalf("outer %T %#v", exprs[0], exprs[0])
	}
	inner, ok := outer.Members[1].Value.(*ast.TupleLiteral)
	if !ok || len(inner.Members) != 1 {
		t.Fatalf("inner %T", outer.Members[1].Value)
	}
	x, okx := outer.Members[0].Value.(*ast.FunctionIdentifier)
	y, oky := inner.Members[0].Value.(*ast.FunctionIdentifier)
	z, okz := exprs[1].(*ast.FunctionIdentifier)
	if !okx || !oky || !okz {
		t.Fatalf("unexpected identifier shapes: %T %T %T", outer.Members[0].Value, inner.Members[0].Value, exprs[1])
	}
	if x == y || x == z || y == z {
		t.Fatal("distinct syntax nodes share pointers")
	}
	for _, id := range []*ast.FunctionIdentifier{x, y, z} {
		if id.Source != tokens[0].File || int(id.StartOffset) != strings.Index(input, id.Name) || id.Length != int32(len(id.Name)) {
			t.Fatalf("bad source for %s: %#v", id.Name, id.BaseNode)
		}
	}
}

func TestExpressionNestedTupleAllocations(t *testing.T) {
	s := "x"
	for i := 0; i < 6; i++ {
		s = "(" + s + ",)"
	}
	tokens, err := tok.Tokenize([]byte(s), "memo.tup")
	if err != nil {
		t.Fatal(err)
	}
	allocs := testing.AllocsPerRun(1, func() {
		_, rest, err := Expression(tokens)
		if err != nil || len(rest) != 1 || rest[0].Type != tok.TokEOF {
			t.Fatalf("parse: rest %v err %v", rest, err)
		}
	})
	if allocs > 1000 {
		t.Fatalf("nested tuple allocated %.0f times, want at most 1000", allocs)
	}
}
