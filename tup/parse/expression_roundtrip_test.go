package parse

import (
	"fmt"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
)

func roundTripShape(expr ast.Expression) string {
	switch e := expr.(type) {
	case *ast.AddSubExpression:
		return fmt.Sprintf("add(%s,%s,%s)", e.Operator, roundTripShape(e.Left), roundTripShape(e.Right))
	case *ast.MulDivExpression:
		return fmt.Sprintf("mul(%s,%s,%s)", e.Operator, roundTripShape(e.Left), roundTripShape(e.Right))
	case *ast.TryExpression:
		return fmt.Sprintf("try(%s)", roundTripShape(e.Expression))
	case *ast.UnaryExpression:
		return fmt.Sprintf("unary(%s,%s)", e.Operator, roundTripShape(e.Expression))
	case *ast.PowExpression:
		parts := make([]string, len(e.Operands))
		for i, operand := range e.Operands {
			parts[i] = roundTripShape(operand)
		}
		return fmt.Sprintf("pow(%s)", strings.Join(parts, ","))
	default:
		return fmt.Sprintf("%T:%s", expr, expr.String())
	}
}

func parseRoundTripExpression(t *testing.T, input string) ast.Expression {
	t.Helper()
	tokens, err := tok.Tokenize([]byte(input), "roundtrip.tup")
	if err != nil {
		t.Fatal(err)
	}
	expr, remainder, err := Expression(tokens)
	if err != nil {
		t.Fatalf("parse %q: %v", input, err)
	}
	if len(remainder) != 1 || remainder[0].Type != tok.TokEOF {
		t.Fatalf("parse %q: remaining %v", input, remainder)
	}
	return expr
}

func TestArithmeticStringRoundTripPrecedence(t *testing.T) {
	original := parseRoundTripExpression(t, "(a + b) * c")
	printed := original.String()
	reparsed := parseRoundTripExpression(t, printed)
	if got, want := roundTripShape(reparsed), roundTripShape(original); got != want {
		t.Fatalf("%q became %q: AST %s, want %s", "(a + b) * c", printed, got, want)
	}
}

func TestArithmeticAndTryStringRoundTrip(t *testing.T) {
	for _, input := range []string{
		"a - (b - c)", "a / (b / c)", "a + b * c", "(a + b) ^ c",
		"a ^ (b ^ c)", "-(a + b)", "sum + (try f()) + extra",
		"sum + try f() + extra", "(try f()) * a", "a * (try f()) + extra",
		"a + (b + c)", "(a * b) / c", "(a ^ b) ^ c", "-(-a)", "-(try f())",
	} {
		t.Run(input, func(t *testing.T) {
			original := parseRoundTripExpression(t, input)
			printed := original.String()
			reparsed := parseRoundTripExpression(t, printed)
			if got, want := roundTripShape(reparsed), roundTripShape(original); got != want {
				t.Fatalf("%q became %q: AST %s, want %s", input, printed, got, want)
			}
			if again := reparsed.String(); again != printed {
				t.Fatalf("printing is not stable: %q then %q", printed, again)
			}
		})
	}
}
