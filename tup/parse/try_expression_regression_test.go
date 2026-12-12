package parse

import (
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
)

func TestTryExpressionConsumesKeyword(t *testing.T) {

	tokens, err := tok.Tokenize([]byte("try read_value()"), "try.tup")
	if err != nil {
		t.Fatal(err)
	}
	expr, rest, err := Expression(tokens)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := expr.(*ast.TryExpression); !ok {
		t.Fatalf("expected try expression, got %T", expr)
	}
	if len(rest) != 1 || rest[0].Type != tok.TokEOF {
		t.Fatalf("unexpected remaining tokens: %v", rest)
	}
}

func TestTryExpressionRequiresOperand(t *testing.T) {
	tokens, err := tok.Tokenize([]byte("try"), "try.tup")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := Expression(tokens); err == nil || err == ErrNoMatch {
		t.Fatalf("expected missing operand diagnostic, got %v", err)
	}
}

func TestRemovedTryLoopNamesAreOrdinaryIdentifiers(t *testing.T) {
	for _, input := range []string{"try_break(1)", "try_continue(1)"} {
		tokens, err := tok.Tokenize([]byte(input), "try.tup")
		if err != nil {
			t.Fatal(err)
		}
		expr, rest, err := Expression(tokens)
		if err != nil {
			t.Fatalf("%s: %v", input, err)
		}
		if _, ok := expr.(*ast.FunctionCall); !ok || len(rest) != 1 || rest[0].Type != tok.TokEOF {
			t.Fatalf("%s: expected ordinary call and EOF, got %T, %v", input, expr, rest)
		}
	}
}
