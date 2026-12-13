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
	case *ast.MemberAccess:
		return fmt.Sprintf("member(%s,%s)", roundTripNodeShape(e.Object), e.Member.String())
	case *ast.IndexedAccess:
		return fmt.Sprintf("index(%s,%s)", roundTripShape(e.Object), roundTripShape(e.Index))
	case *ast.SafeIndexedAccess:
		return fmt.Sprintf("safe(%s,%s)", roundTripShape(e.Object), roundTripShape(e.Index))
	case *ast.Range:
		return fmt.Sprintf("range(%s,%s)", roundTripShape(e.StartBound.Value), roundTripShape(e.EndBound.Value))
	case *ast.TupleUpdateExpression:
		members := make([]string, len(e.Members))
		for i, member := range e.Members {
			members[i] = member.Selector.String() + ":" + roundTripShape(member.Value)
		}
		return fmt.Sprintf("update(%s,%s)", roundTripShape(e.Object), strings.Join(members, ","))
	case *ast.FunctionCall:
		args := []string{}
		if e.Arguments != nil && e.Arguments.Args != nil {
			for _, arg := range e.Arguments.Args.Args {
				args = append(args, fmt.Sprintf("%t:%s", arg.Spread, roundTripShape(arg.Expr)))
			}
		}
		if e.Arguments != nil && e.Arguments.LabeledArgs != nil {
			for _, arg := range e.Arguments.LabeledArgs.Args {
				label := ""
				if arg.Identifier != nil {
					label = arg.Identifier.String()
				}
				if arg.Ordinal != nil {
					label = arg.Ordinal.String()
				}
				args = append(args, fmt.Sprintf("%s:%t:%s", label, arg.Argument.Spread, roundTripShape(arg.Argument.Expr)))
			}
		}
		partial := e.Arguments != nil && e.Arguments.PartialApplication
		types := ""
		if e.ParameterTypes != nil {
			types = e.ParameterTypes.String()
		}
		block := ""
		if e.FunctionBlock != nil {
			block = e.FunctionBlock.String()
		}
		return fmt.Sprintf("call(%s,%s;partial=%t;types=%s;block=%s)", roundTripShape(e.Function), strings.Join(args, ","), partial, types, block)
	case *ast.ChainedExpression:
		parts := []string{roundTripNodeShape(e.Initial)}
		for _, call := range e.FunctionCalls {
			parts = append(parts, roundTripShape(call))
		}
		return fmt.Sprintf("pipe(%s)", strings.Join(parts, ","))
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

func roundTripNodeShape(node ast.Node) string {
	if expr, ok := node.(ast.Expression); ok {
		return roundTripShape(expr)
	}
	return fmt.Sprintf("%T:%s", node, node.String())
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

func TestGroupedPostfixReceiverRoundTrip(t *testing.T) {
	input := "(a + b).field"
	original := parseRoundTripExpression(t, input)
	printed := original.String()
	reparsed := parseRoundTripExpression(t, printed)
	if got, want := roundTripShape(reparsed), roundTripShape(original); got != want {
		t.Fatalf("%q became %q: AST %s, want %s", input, printed, got, want)
	}
}

func TestPostfixAndPipelineRoundTrip(t *testing.T) {
	for _, input := range []string{
		"(a + b)[0]", "(a + b)[0]!", "(a + b).(x: 1)", "(a + b)(x)",
		"(try f()).field", "(a || b).field", "(a + b).field[0](x)",
		"(try f()) |> g()", "(a |> f()) |> g()", "factory()(x)",
		"(1).field", "(1).0", "(1.5).field", "(1.5).0", "([1, 2])[0]", "(a..b)[0]",
		"(if a { b } else { c }).field", "(return a).field", "(a |> f()).field",
		"(try f())(x)", "(a + b).(x: c + d)",
		"(a + b)(name: c + d)", "(try f()) |> g(x: a + b)",
		"(a.0).1", "(a.0).1.field", "((1).0).1",
		"(1.0).0", "(1.5e2).0", "(1.5).0 .1",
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

func TestFloatNumericMemberPrintUsesSpace(t *testing.T) {
	for _, tt := range []struct {
		input, wantPrint string
	}{
		{"(1.5).0", "1.5 .0"},
		{"(1.0).0", "1.0 .0"},
		{"(1.5e2).0", "1.5e2 .0"},
		{"(1.5).0 .1", "1.5 .0 .1"},
	} {
		t.Run(tt.input, func(t *testing.T) {
			original := parseRoundTripExpression(t, tt.input)
			if got := original.String(); got != tt.wantPrint {
				t.Fatalf("print %q: got %q, want %q", tt.input, got, tt.wantPrint)
			}
		})
	}
}

func TestLabeledRenameOriginalRoundTrip(t *testing.T) {
	for _, input := range []string{
		"f() { |(a: b)| a }",
		"f() { |(a: b, c: d)| a }",
		"for (a: b) in xs { a }",
		"inline for (a: b) in xs { a }",
	} {
		t.Run(input, func(t *testing.T) {
			original := parseRoundTripExpression(t, input)
			printed := original.String()
			if !strings.Contains(printed, ":") {
				t.Fatalf("printed drop rename originals: %q became %q", input, printed)
			}
			reparsed := parseRoundTripExpression(t, printed)
			if got, want := roundTripShape(reparsed), roundTripShape(original); got != want {
				t.Fatalf("%q became %q: AST %s, want %s", input, printed, got, want)
			}
			if again := reparsed.String(); again != printed {
				t.Fatalf("printing is not stable: %q then %q", printed, again)
			}
		})
	}

	lhs := ast.NewLabeledAssignmentLHS([]ast.Rename{
		ast.NewRenameType(ast.NewTypeIdentifier("A", nil, 0, 1), ast.NewTypeIdentifier("B", nil, 0, 1)),
	})
	if got, want := lhs.String(), "(A: B)"; got != want {
		t.Fatalf("LabeledAssignmentLHS type rename String = %q, want %q", got, want)
	}
}

func TestBlockLabeledAssignmentRoundTrip(t *testing.T) {
	for _, input := range []string{
		"{ (a) = t\na }",
		"{ (a: b) = t\na }",
		"{ (a: b, c: d) = t\na }",
		"if true { (a: b) = t\na } else { 0 }",
		"for i in xs { (a: b) = i\na }",
		"inline for (a: b) in xs { (c: d) = a\nc }",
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

func TestMetaExpressionStringIsStable(t *testing.T) {
	input := "$(zeta: 1, alpha: 2, mu: 3)"
	original := parseRoundTripExpression(t, input)
	first := original.String()
	for i := 0; i < 50; i++ {
		if got := original.String(); got != first {
			t.Fatalf("MetaExpression.String unstable: first %q then %q", first, got)
		}
	}
	if want := "$(alpha: 2, mu: 3, zeta: 1)"; first != want {
		t.Fatalf("MetaExpression.String = %q, want sorted keys %q", first, want)
	}
	reparsed := parseRoundTripExpression(t, first)
	if again := reparsed.String(); again != first {
		t.Fatalf("printing is not stable after reparse: %q then %q", first, again)
	}
}

func TestRangeBoundRoundTrip(t *testing.T) {
	for _, input := range []string{
		"a..(b + c)", "a..(b || c)", "a..(-b)",
		"a..(try f())", "a..(b..c)", "a..b", "if a..(b + c) { x }",
		"a.0 .1..c", "1 .0..c", "a..1 .0", "a..b.0 .1",
		"1.5 .0..c", "(1.5).0..c",
		"(a + b)..c", "(a)..c", "(a.0)..c", "(1).0..c", "(a + b)[0]..c",
		"(a..b)..c", "(if a { b } else { c })..d",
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
