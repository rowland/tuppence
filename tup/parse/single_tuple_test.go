package parse

import (
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
)

func TestSingleElementTuple(t *testing.T) {
	tokens, err := tok.Tokenize([]byte("(x,)"), "test.tup")
	if err != nil {
		t.Fatal(err)
	}
	expr, rest, err := Expression(tokens)
	if err != nil || peek(skipTrivia(rest)).Type != tok.TokEOF {
		t.Fatalf("parse: %v, rest=%v", err, tok.Types(rest))
	}
	tuple, ok := expr.(*ast.TupleLiteral)
	if !ok || tuple.Labeled || len(tuple.Members) != 1 || tuple.Members[0].Value.String() != "x" {
		t.Fatalf("got %#v", expr)
	}
	if got := tuple.String(); got != "(x,)" {
		t.Fatalf("serialized tuple = %q", got)
	}
	if tuple.Source == nil || tuple.StartOffset != 0 || tuple.Length != 4 {
		t.Fatalf("tuple span: %#v", tuple.BaseNode)
	}
	id := tuple.Members[0].Value
	if id.Pos().Offset != 1 || id.End().Offset != 2 {
		t.Fatalf("member span: %#v", id)
	}
}

func TestTupleEmptySlotsRejected(t *testing.T) {
	for _, input := range []string{"(x,,)", "(x,,y)", "(x,y,,)", "(,x)", "((x,,),)"} {
		t.Run(input, func(t *testing.T) {
			tokens, err := tok.Tokenize([]byte(input), "test.tup")
			if err != nil {
				t.Fatal(err)
			}
			_, rest, err := Expression(tokens)
			if err == nil && peek(skipTrivia(rest)).Type == tok.TokEOF {
				t.Fatalf("accepted %q", input)
			}
		})
	}
}

func TestNestedSingleTupleTriviaAndSpans(t *testing.T) {
	input := "( # outer\n (x, # inner\n ), # tail\n)"
	tokens, err := tok.Tokenize([]byte(input), "test.tup")
	if err != nil {
		t.Fatal(err)
	}
	expr, rest, err := Expression(tokens)
	if err != nil || peek(skipTrivia(rest)).Type != tok.TokEOF {
		t.Fatalf("parse: %v, rest=%v", err, tok.Types(rest))
	}
	outer, ok := expr.(*ast.TupleLiteral)
	if !ok || len(outer.Members) != 1 {
		t.Fatalf("outer: %#v", expr)
	}
	inner, ok := outer.Members[0].Value.(*ast.TupleLiteral)
	if !ok || len(inner.Members) != 1 || inner.Members[0].Value.String() != "x" {
		t.Fatalf("inner: %#v", outer.Members[0].Value)
	}
	if outer.String() != "((x,),)" {
		t.Fatalf("serialized: %s", outer)
	}
	if outer.Pos().Offset != 0 || outer.End().Offset != len(input) || inner.Pos().Offset != 11 || inner.End().Offset != 25 {
		t.Fatalf("spans outer=%v..%v inner=%v..%v", outer.Pos().Offset, outer.End().Offset, inner.Pos().Offset, inner.End().Offset)
	}
}
