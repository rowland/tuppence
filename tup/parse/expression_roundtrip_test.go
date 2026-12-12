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
	case *ast.LogicalOrExpression:
		parts := make([]string, len(e.Operands))
		for i, operand := range e.Operands {
			parts[i] = roundTripShape(operand)
		}
		return fmt.Sprintf("or(%s)", strings.Join(parts, ","))
	case *ast.LogicalAndExpression:
		parts := make([]string, len(e.Operands))
		for i, operand := range e.Operands {
			parts[i] = roundTripShape(operand)
		}
		return fmt.Sprintf("and(%s)", strings.Join(parts, ","))
	case *ast.RelationalComparison:
		return fmt.Sprintf("compare(%s,%s,%s)", e.Operator, roundTripShape(e.Left), roundTripShape(e.Right))
	case *ast.TypeComparison:
		return fmt.Sprintf("is(%s,%T:%s)", roundTripShape(e.Left), e.Right, e.Right.String())
	case *ast.AddSubExpression:
		return fmt.Sprintf("add(%s,%s,%s)", e.Operator, roundTripShape(e.Left), roundTripShape(e.Right))
	case *ast.MulDivExpression:
		return fmt.Sprintf("mul(%s,%s,%s)", e.Operator, roundTripShape(e.Left), roundTripShape(e.Right))
	case *ast.TryExpression:
		return fmt.Sprintf("try(%s)", roundTripShape(e.Expression))
	case *ast.ReturnExpression:
		return fmt.Sprintf("return(%s)", roundTripOptionalShape(e.Expression))
	case *ast.BreakExpression:
		return fmt.Sprintf("break(%s)", roundTripOptionalShape(e.Expression))
	case *ast.ContinueExpression:
		return fmt.Sprintf("continue(%s)", roundTripOptionalShape(e.Expression))
	case *ast.IfExpression:
		parts := make([]string, len(e.Conditions))
		for i, condition := range e.Conditions {
			parts[i] = roundTripShape(condition.(ast.Expression))
		}
		blocks := make([]string, len(e.Blocks))
		for i, block := range e.Blocks {
			blocks[i] = roundTripShape(block.Body.Expression)
		}
		return fmt.Sprintf("if(%s;%s;else=%t)", strings.Join(parts, ","), strings.Join(blocks, ","), e.HasElse)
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

func roundTripOptionalShape(expr ast.Expression) string {
	if expr == nil {
		return "<none>"
	}
	return roundTripShape(expr)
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

func TestLogicalStringRoundTripGrouping(t *testing.T) {
	input := "(a || b) && c"
	original := parseRoundTripExpression(t, input)
	printed := original.String()
	reparsed := parseRoundTripExpression(t, printed)
	if got, want := roundTripShape(reparsed), roundTripShape(original); got != want {
		t.Fatalf("%q became %q: AST %s, want %s", input, printed, got, want)
	}
}

func TestLogicalAndComparisonStringRoundTrip(t *testing.T) {
	for _, input := range []string{
		"a || (b || c)", "(a || b) || c", "a && (b && c)", "(a && b) && c",
		"(a && b) || c", "a || b && c", "a && (try f()) && c",
		"(try f()) || c", "(return a) && b", "(a < b) == c", "a == (b < c)",
		"(a || b) == c", "(a + b) < (c * d)", "(try f()) == c", "(a == b) is Bool",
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

func TestArithmeticStringRoundTripPrecedence(t *testing.T) {
	original := parseRoundTripExpression(t, "(a + b) * c")
	printed := original.String()
	reparsed := parseRoundTripExpression(t, printed)
	if got, want := roundTripShape(reparsed), roundTripShape(original); got != want {
		t.Fatalf("%q became %q: AST %s, want %s", "(a + b) * c", printed, got, want)
	}
}

func TestConditionalUnaryOperandRoundTrip(t *testing.T) {
	input := "-(if a { b } else { c })"
	original := parseRoundTripExpression(t, input)
	printed := original.String()
	reparsed := parseRoundTripExpression(t, printed)
	if got, want := roundTripShape(reparsed), roundTripShape(original); got != want {
		t.Fatalf("%q became %q: AST %s, want %s", input, printed, got, want)
	}
	if again := reparsed.String(); again != printed {
		t.Fatalf("printing is not stable: %q then %q", printed, again)
	}
}

func TestControlTransferArithmeticOperandRoundTrip(t *testing.T) {
	for _, input := range []string{
		"(return a) + b", "a + (return b)", "a + (return b) + c", "-(return a)", "(return) + b",
		"(break a) * b", "a * (break b)", "(break) * b",
		"(continue a) ^ b", "a ^ (continue b)", "(continue) ^ b",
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

func TestSpecialUnaryOperandsRoundTrip(t *testing.T) {
	for _, input := range []string{
		"-(typeof(x))", "-(import(\"x\"))", "-(array(Int))", "-(Person())", "-($(name: \"x\"))",
		"-(switch x { 1 { a } else { b } })", "-(for acc = 0; i in items { acc })",
		"-(inline for acc = 0; i in items { acc })", "-(a..b)",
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
