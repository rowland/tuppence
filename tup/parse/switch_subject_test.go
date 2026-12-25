package parse

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
	"strings"
	"testing"
)

func TestSwitchBeforeCallBlock(t *testing.T) {
	for _, sub := range []string{"f()", "f() # abc\n", "Int(x)", "array(Int,2)", "f().next()", "switch f() { 0 { 1 } }"} {
		left := "switch " + sub + " { 1 { 2 } }"
		input := left + " + g() { |x| x }"
		tokens, err := tok.Tokenize([]byte(input), "test.tup")
		if err != nil {
			t.Fatal(err)
		}
		expr, rest, err := Expression(tokens)
		if err != nil || len(rest) != 1 || rest[0].Type != tok.TokEOF {
			t.Errorf("%s: %v %v", input, err, tok.Types(rest))
			continue
		}
		sum := expr.(*ast.AddSubExpression)
		if int(sum.Left.(*ast.SwitchExpression).End().Offset) != len(left) || sum.Right.(*ast.FunctionCall).FunctionBlock == nil {
			t.Error(input)
		}
	}
}

func TestSwitchSubjectMalformed(t *testing.T) {
	for _, input := range []string{
		"switch f() { }", "switch f() { 1 }", "switch f() { 1 { 2 } else }", "switch f() { 1 { 2 }", "switch f() { |x| x } { 1, { 2 } }", "switch f( { 1 { 2 } }",
	} {
		tokens, err := tok.Tokenize([]byte(input), "test.tup")
		if err != nil {
			t.Fatal(err)
		}
		if sw, rest, err := SwitchExpression(tokens); err == nil || sw != nil {
			t.Errorf("%s: got %v, rest %v", input, sw, tok.Types(rest))
		}
	}
}

func TestSwitchSubjectBoundaries(t *testing.T) {
	for _, subject := range []string{
		"switch f() { 1 { 2 } }", "(bump(base))", "Int(base)", "array(Int, 2)",
		"f() # hi\n", "Int(x) # hi\n", "array(Int, 2) # hi\n",
		"base + bump(base)", "(f() { |x| x }).next()", "(Int(base) { it })", "(array(Int, 2) { it })",
	} {
		input := "switch " + subject + " { 3 { 4 } } trailing"
		tokens, err := tok.Tokenize([]byte(input), "test.tup")
		if err != nil {
			t.Fatal(err)
		}
		sw, rest, err := SwitchExpression(tokens)
		if err != nil || len(rest) != 2 || rest[0].Value() != "trailing" || rest[1].Type != tok.TokEOF || sw.Cases[0].Condition.String() != "3" {
			t.Errorf("%s: %v, rest %v", input, err, tok.Types(rest))
		}
	}
}

func TestSwitchSubjectNesting(t *testing.T) {
	const depth = 32
	prefix := strings.Repeat("switch f() { 1 { ", depth)
	suffix := strings.Repeat(" } }", depth)
	const malformed = "switch f() { 2, { 1 } }"
	for _, inner := range []string{"switch f() { 2, 8 { 1 } else { 0 } }", malformed} {
		input := prefix + inner + suffix
		tokens, err := tok.Tokenize([]byte(input), "nested.tup")
		if err != nil {
			t.Fatal(err)
		}
		expr, rest, err := Expression(tokens)
		if inner == malformed {
			if err == nil || expr != nil || len(rest) == 0 || rest[0].Type != tok.TokOpenBrace || int(rest[0].Offset) != len(prefix)+len("switch f() { 2, ") {
				t.Fatalf("malformed case: %v, remaining %v", err, tok.Types(rest))
			}
			continue
		}
		if err != nil || len(rest) != 1 || rest[0].Type != tok.TokEOF {
			t.Fatalf("nested switch: %v, remaining %v", err, tok.Types(rest))
		}
		for range depth {
			expr = expr.(*ast.SwitchExpression).Cases[0].Body.Body.Expression
		}
		sw := expr.(*ast.SwitchExpression)
		if _, ok := sw.Cases[0].Condition.(*ast.ListMatch); !ok || sw.ElseBlock == nil || input[sw.Pos().Offset:sw.End().Offset] != inner {
			t.Fatalf("inner switch: %s", sw)
		}
	}
}

func TestSwitchCallSubject(t *testing.T) {
	for _, tc := range []struct {
		subject, cases string
		block          bool
	}{
		{"bump(base)", "2, 8 { 1 } else { 0 }", false},
		{"bump(base)", "2 { 1 } else { 0 }", false},
		{"bump(base)", "2 { 1 }", false},
		{"obj.bump[Int](base)", "2 { 1 }", false},
		{"bump(inner() { |x| x })", "2 { 1 }", false},
		{"(bump(base) { 4 }).next()", "2 { 1 }", false},
		{"(bump(base) { |x| x })", "2 { 1 }", true},
		{"(bump(base) { 2 { 1 } })", "8 { 0 }", true},
	} {
		swText := "switch " + tc.subject + " { " + tc.cases + " }"
		t.Run(swText, func(t *testing.T) {
			input := "foo = fn(base: Int) Int { " + swText + " }"
			tokens, err := tok.Tokenize([]byte(input), "test.tup")
			if err != nil {
				t.Fatal(err)
			}
			decl, rest, err := FunctionDeclaration(tokens)
			if err != nil || len(rest) != 1 || rest[0].Type != tok.TokEOF {
				t.Fatalf("declaration: %v, remaining %v", err, tok.Types(rest))
			}
			sw := decl.Body.Body.Expression.(*ast.SwitchExpression)
			call := sw.Expression.(*ast.FunctionCall)
			if (call.FunctionBlock != nil) != tc.block || len(sw.Cases) != 1 {
				t.Fatalf("unexpected switch: %s", sw)
			}
			callText := tc.subject
			if tc.block { // Grouping parentheses are not part of the call span.
				callText = callText[1 : len(callText)-1]
			}
			for node, want := range map[ast.Node]string{sw: swText, call: callText} {
				if got := input[node.Pos().Offset:node.End().Offset]; got != want {
					t.Errorf("span %q, want %q", got, want)
				}
			}
		})
	}
}
