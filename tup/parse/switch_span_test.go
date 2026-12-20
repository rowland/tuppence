package parse

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
	"testing"
)

func TestSwitchExpressionSpan(t *testing.T) {
	const inner = "switch n { 2 { 3 } }"
	const outer = "switch x { 1 { " + inner + " } else { 4 } # end\n }"
	input := "  " + outer + " # trailing\n"
	tokens, err := tok.Tokenize([]byte(input), "test.tup")
	if err != nil {
		t.Fatal(err)
	}
	sw, _, err := SwitchExpression(tokens)
	if err != nil {
		t.Fatal(err)
	}
	for expr, want := range map[*ast.SwitchExpression]string{sw: outer, sw.Cases[0].Body.Body.Expression.(*ast.SwitchExpression): inner} {
		if got := input[expr.Pos().Offset:expr.End().Offset]; got != want {
			t.Errorf("span %q, want %q", got, want)
		}
	}
}
