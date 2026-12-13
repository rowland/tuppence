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

func TestTryAsAdditionOperand(t *testing.T) {
	tokens, err := tok.Tokenize([]byte("sum + try process_item(item)"), "try.tup")
	if err != nil {
		t.Fatal(err)
	}
	expr, rest, err := Expression(tokens)
	if err != nil {
		t.Fatal(err)
	}
	add, ok := expr.(*ast.AddSubExpression)
	if !ok {
		t.Fatalf("expected addition, got %T", expr)
	}
	tryExpr, ok := add.Right.(*ast.TryExpression)
	if !ok {
		t.Fatalf("expected try as right operand, got %T", add.Right)
	}
	if _, ok := tryExpr.Expression.(*ast.FunctionCall); !ok {
		t.Fatalf("expected tried function call, got %T", tryExpr.Expression)
	}
	if len(rest) != 1 || rest[0].Type != tok.TokEOF {
		t.Fatalf("unexpected remaining tokens: %v", rest)
	}
}

func TestTryOperandExtendsThroughFollowingExpression(t *testing.T) {
	tokens, err := tok.Tokenize([]byte("sum + try process_item(item) + extra"), "try.tup")
	if err != nil {
		t.Fatal(err)
	}
	expr, rest, err := Expression(tokens)
	if err != nil {
		t.Fatal(err)
	}
	outer, ok := expr.(*ast.AddSubExpression)
	if !ok {
		t.Fatalf("expected outer addition, got %T", expr)
	}
	tried, ok := outer.Right.(*ast.TryExpression)
	if !ok {
		t.Fatalf("expected try as right operand, got %T", outer.Right)
	}
	if _, ok := tried.Expression.(*ast.AddSubExpression); !ok {
		t.Fatalf("expected try to enclose following addition, got %T", tried.Expression)
	}
	if len(rest) != 1 || rest[0].Type != tok.TokEOF {
		t.Fatalf("unexpected remaining tokens: %v", rest)
	}
}

func TestGroupedTryOperandEndsBeforeFollowingOperator(t *testing.T) {
	tokens, err := tok.Tokenize([]byte("sum + (try process_item(item)) + extra"), "try.tup")
	if err != nil {
		t.Fatal(err)
	}
	expr, rest, err := Expression(tokens)
	if err != nil {
		t.Fatal(err)
	}
	outer, ok := expr.(*ast.AddSubExpression)
	if !ok {
		t.Fatalf("expected outer addition, got %T", expr)
	}
	left, ok := outer.Left.(*ast.AddSubExpression)
	if !ok {
		t.Fatalf("expected left addition, got %T", outer.Left)
	}
	if _, ok := left.Right.(*ast.TryExpression); !ok {
		t.Fatalf("expected grouped try, got %T", left.Right)
	}
	if len(rest) != 1 || rest[0].Type != tok.TokEOF {
		t.Fatalf("unexpected remaining tokens: %v", rest)
	}
}

func TestTryAsMultiplicationOperand(t *testing.T) {
	tokens, err := tok.Tokenize([]byte("scale * try read_value()"), "try.tup")
	if err != nil {
		t.Fatal(err)
	}
	expr, rest, err := Expression(tokens)
	if err != nil {
		t.Fatal(err)
	}
	mul, ok := expr.(*ast.MulDivExpression)
	if !ok {
		t.Fatalf("expected multiplication, got %T", expr)
	}
	if _, ok := mul.Right.(*ast.TryExpression); !ok {
		t.Fatalf("expected try as right operand, got %T", mul.Right)
	}
	if len(rest) != 1 || rest[0].Type != tok.TokEOF {
		t.Fatalf("unexpected remaining tokens: %v", rest)
	}
}

func TestTryAsOperandRequiresExpression(t *testing.T) {
	tokens, err := tok.Tokenize([]byte("sum + try"), "try.tup")
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = Expression(tokens)
	if err == nil || err == ErrNoMatch {
		t.Fatalf("expected missing operand diagnostic, got %v", err)
	}
	parseErr, ok := err.(*Error)
	if !ok || parseErr.Expecting != "expression" || parseErr.Got == "try" {
		t.Fatalf("unexpected diagnostic: %v", err)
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
