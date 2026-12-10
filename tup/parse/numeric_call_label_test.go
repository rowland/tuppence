package parse

import (
	"testing"

	"github.com/rowland/tuppence/tup/tok"
)

func TestMultilineCallLabels(t *testing.T) {
	for _, input := range []string{"f(\n0: x)", "f(x,\n0: y)", "f(0: x,\n1: y)", "f(\nname: x)", "f(x,\nname: y)", "f(\nx,\ny)"} {
		t.Run(input, func(t *testing.T) {
			tokens, err := tok.Tokenize([]byte(input), "test.tup")
			if err != nil {
				t.Fatal(err)
			}
			_, rest, err := Expression(tokens)
			if err != nil || len(rest) != 1 || rest[0].Type != tok.TokEOF {
				t.Fatalf("remaining=%v error=%v", rest, err)
			}
		})
	}
}

func TestNumericCallArgumentLabels(t *testing.T) {
	for _, input := range []string{"f(0: x)", "Foo(2: x, 0: y)", "f(x, 2: y, name: z, 0: w)", "Foo(9999999999999999999999999999999999999999: x)"} {
		t.Run(input, func(t *testing.T) {
			tokens, err := tok.Tokenize([]byte(input), "test.tup")
			if err != nil {
				t.Fatal(err)
			}
			expr, rest, err := Expression(tokens)
			if err != nil || len(rest) != 1 || rest[0].Type != tok.TokEOF {
				t.Fatalf("parse %q: expression=%v remaining=%v error=%v", input, expr, rest, err)
			}
			if expr.String() != input {
				t.Fatalf("got %q, want %q", expr.String(), input)
			}
		})
	}
}
