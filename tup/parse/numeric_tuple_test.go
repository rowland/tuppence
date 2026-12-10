package parse

import (
	"github.com/rowland/tuppence/tup/tok"
	"strings"
	"testing"
)

func TestNumericTupleDiagnosticLocations(t *testing.T) {
	for _, tc := range []struct {
		input, expecting, got string
		column                int
	}{
		{"(1: x)\nnext = 2", "dense tuple slots", "1", 1},
		{"(0: x, 0: y)\nnext = 2", "unique tuple slots", "0", 7},
		{"(0: x, y: z)", "numeric tuple without identifier labels", "y", 7},
		{"(0: x, y)", "numeric label after numeric tuple label", "y", 7},
		{"(0: (1: x))", "dense tuple slots", "1", 5},
	} {
		t.Run(tc.input, func(t *testing.T) {
			tokens, err := tok.Tokenize([]byte(tc.input), "test.tup")
			if err != nil {
				t.Fatal(err)
			}
			_, _, err = Expression(tokens)
			e, ok := err.(*Error)
			if !ok {
				t.Fatalf("got %v", err)
			}
			if e.Expecting != tc.expecting || e.Got != tc.got || e.Line != 0 || e.Column != tc.column {
				t.Fatalf("got %#v", e)
			}
		})
	}
}

func TestNumericTupleBareBlockStatements(t *testing.T) {
	for _, input := range []string{"f = fn() Int { (0: 1)\n 1 }", "f = fn() Int { if true { (0: 1)\n 1 } else { 2 } }"} {
		t.Run(input, func(t *testing.T) {
			tokens, err := tok.Tokenize([]byte(input), "test.tup")
			if err != nil {
				t.Fatal(err)
			}
			_, rest, err := FunctionDeclaration(tokens)
			if err != nil || peek(skipTrivia(rest)).Type != tok.TokEOF {
				t.Fatalf("err=%v rest=%v", err, tok.Types(rest))
			}
		})
	}
}

func TestNumericTupleCommentsAndTrailingComma(t *testing.T) {
	input := "(\n 1: second(), # hi\n 0: first(), # bye\n)"
	tokens, err := tok.Tokenize([]byte(input), "test.tup")
	if err != nil {
		t.Fatal(err)
	}
	tuple, rest, err := TupleLiteral(tokens)
	if err != nil || peek(skipTrivia(rest)).Type != tok.TokEOF {
		t.Fatalf("parse: %v, rest=%v", err, tok.Types(rest))
	}
	if tuple.String() != "(1: second(), 0: first())" {
		t.Fatalf("got %s", tuple)
	}
}

func TestNestedNumericTupleDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		input, expecting, got string
		column                int
	}{
		{"(1, (1: x))", "dense tuple slots", "1", 5},
		{"(1,(0:))", "tuple member expression", ")", 6},
		{"[(1, (1: x))]", "dense tuple slots", "1", 6},
		{"(1, [(0:)])", "tuple member expression", ")", 8},
	} {
		t.Run(tc.input, func(t *testing.T) {
			tokens, err := tok.Tokenize([]byte(tc.input), "test.tup")
			if err != nil {
				t.Fatal(err)
			}
			_, _, err = Expression(tokens)
			e, ok := err.(*Error)
			if !ok {
				t.Fatalf("got %v, want diagnostic", err)
			}
			if e.Expecting != tc.expecting || e.Got != tc.got || e.Line != 0 || e.Column != tc.column {
				t.Fatalf("got %#v", e)
			}
		})
	}
}

func TestNestedNumericTupleBlockDiagnostic(t *testing.T) {
	input := "f = fn() Int { (1, (1: x)) }"
	tokens, err := tok.Tokenize([]byte(input), "test.tup")
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = FunctionDeclaration(tokens)
	e, ok := err.(*Error)
	if !ok || e.Expecting != "dense tuple slots" || e.Got != "1" || e.Line != 0 || e.Column != strings.Index(input, "1: x") {
		t.Fatalf("got %#v", err)
	}
}

func TestTupleAndArrayOptionalMembersRemainRecoverable(t *testing.T) {
	for _, input := range []string{"(1)", "(1, 2,)", "[]", "[1,]"} {
		t.Run(input, func(t *testing.T) {
			tokens, err := tok.Tokenize([]byte(input), "test.tup")
			if err != nil {
				t.Fatal(err)
			}
			_, rest, err := Expression(tokens)
			if err != nil || peek(skipTrivia(rest)).Type != tok.TokEOF {
				t.Fatalf("err=%v rest=%v", err, tok.Types(rest))
			}
		})
	}
}

func TestInvalidNumericTupleNested(t *testing.T) {
	for _, input := range []string{"f((1: x))", "[(1: x)]", "((1: x), 2)", "(1, (1: x))", "Foo = type(value: (1: x))"} {
		tokens, err := tok.Tokenize([]byte(input), "test.tup")
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(input, "Foo") {
			_, _, err = TypeDeclaration(tokens)
		} else {
			_, _, err = Expression(tokens)
		}
		if err == nil {
			t.Errorf("accepted %s", input)
		}
	}
}

func TestNumericTupleDefault(t *testing.T) {
	input := "Foo = type(value: (1: second(), 0: first()))"
	tokens, err := tok.Tokenize([]byte(input), "test.tup")
	if err != nil {
		t.Fatal(err)
	}
	decl, rest, err := TypeDeclaration(tokens)
	if err != nil || peek(skipTrivia(rest)).Type != tok.TokEOF {
		t.Fatalf("parse: %v rest=%v", err, tok.Types(rest))
	}
	if decl.String() != input {
		t.Fatalf("got %s", decl.String())
	}
}

func TestNumericTupleNestedExpressions(t *testing.T) {
	for _, input := range []string{"f((1: second(), 0: first()))", "[(0: first())]", "((0: first()), 1: second())"} {
		tokens, err := tok.Tokenize([]byte(input), "test.tup")
		if err != nil {
			t.Fatal(err)
		}
		_, rest, err := Expression(tokens)
		if err != nil || peek(skipTrivia(rest)).Type != tok.TokEOF {
			t.Errorf("%s: err=%v rest=%v", input, err, tok.Types(rest))
		}
	}
}

func TestNumericTupleInvalid(t *testing.T) {
	for _, input := range []string{"(1: x)", "(0: x, 00: y)", "(x, 0: y)", "(0: x, y: z)", "(y: z, 0: x)", "(0: x, y)", "(999999999999999999999999999999999999: x)", "(0:)", "(0: x,,)"} {
		t.Run(input, func(t *testing.T) {
			tokens, err := tok.Tokenize([]byte(input), "test.tup")
			if err != nil {
				t.Fatal(err)
			}
			_, _, err = TupleLiteral(tokens)
			if err == nil {
				t.Fatalf("accepted %s", input)
			}
		})
	}
}

func TestNumericTupleSpellingAndPrefix(t *testing.T) {
	for _, input := range []string{"(000_1: second(), 0_0: first())", "(first(), 1: second())"} {
		tokens, err := tok.Tokenize([]byte(input), "test.tup")
		if err != nil {
			t.Fatal(err)
		}
		tuple, _, err := TupleLiteral(tokens)
		if err != nil {
			t.Fatalf("%s: %v", input, err)
		}
		if tuple.String() != input {
			t.Fatalf("got %s", tuple)
		}
	}
}
func TestNumericTupleSourceOrder(t *testing.T) {
	input := "(1: second(), 0: first())"
	tokens, err := tok.Tokenize([]byte(input), "test.tup")
	if err != nil {
		t.Fatal(err)
	}
	tuple, rest, err := TupleLiteral(tokens)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(skipTrivia(rest)) != 1 || skipTrivia(rest)[0].Type != tok.TokEOF {
		t.Fatalf("remaining: %v", rest)
	}
	if got := tuple.String(); got != input {
		t.Fatalf("got %q, want %q", got, input)
	}
}
