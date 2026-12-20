package parse

import (
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
)

func TestInitializedForExpressionSpan(t *testing.T) {
	const innerBlock = "{ n - 1 }"
	const inner = "for n = x; n > 0 " + innerBlock
	const outerBlock = "{\n  " + inner + " # step\n}"
	const outer = "for i = x; i > 0 " + outerBlock
	const swapBlock = "{ (b, a, n - 1) }"
	const swap = "for a, b, n = (x, y, k); n > 0 " + swapBlock
	for _, loop := range []string{outer, swap} {
		input := "# π\n  " + loop + " # trailing\n"
		tokens, err := tok.Tokenize([]byte(input), "test.tup")
		if err != nil {
			t.Fatal(err)
		}
		expr, rest, err := ForExpression(tokens)
		if err != nil || peek(skipTrivia(rest)).Type != tok.TokEOF {
			t.Fatalf("ForExpression(%q): rest %v, err %v", input, rest, err)
		}
		check := func(node ast.Node, want string) {
			t.Helper()
			start := strings.Index(input, want)
			if pos, end := node.Pos(), node.End(); pos.Filename != "test.tup" || end.Filename != "test.tup" || pos.Offset != start || end.Offset != start+len(want) {
				t.Errorf("%q: got %s [%d,%d), want test.tup [%d,%d)", want, pos.Filename, pos.Offset, end.Offset, start, start+len(want))
			}
		}
		check(expr, loop)
		if loop == swap {
			check(expr.Block, swapBlock)
			continue
		}
		check(expr.Block, outerBlock)
		nested := expr.Block.Expression.(*ast.ForExpression)
		check(nested, inner)
		check(nested.Block, innerBlock)
	}
}
