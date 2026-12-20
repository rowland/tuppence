package parse

import (
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
)

func TestContractIntegerSelectors(t *testing.T) {
	for _, tc := range []struct {
		text     string
		base     int
		overflow bool
	}{
		{"0", 10, false},
		{"100_000", 10, false},
		{"-0x80", 16, false},
		{"-9_223_372_036_854_775_808", 10, false},
		{"0x1_0000_0000_0000_0000", 16, true},
		{"-0x1_0000_0000_0000_0000", 16, true},
	} {
		t.Run(tc.text, func(t *testing.T) {
			src := "new[a, " + tc.text + "] = fn(" + tc.text + ") a"
			tokens, err := tok.Tokenize([]byte(src), "contract.tup")
			if err != nil {
				t.Fatal(err)
			}
			op, rest, err := ContractFunction(tokens)
			if err != nil || rest[0].Type != tok.TokEOF || op.String() != src || op.LHS.BoundedTypeParameter != nil {
				t.Fatal(op, rest, err)
			}
			check := func(node ast.Node, start int, text string) {
				t.Helper()
				if node.Pos().Offset != start || node.End().Offset != start+len(text) || node.String() != text {
					t.Fatalf("%T %q span %v..%v; want %q at %d", node, node.String(), node.Pos(), node.End(), text, start)
				}
			}
			check(op, 0, src)
			check(op.LHS, 0, strings.Split(src, " = ")[0])
			selectors := op.LHS.ParameterTypes.Parameters
			check(selectors[0], 4, "a")
			for i, node := range []ast.Node{selectors[1], op.Type.Parameters[0].(*ast.Parameter).Type} {
				check(node, []int{strings.Index(src, tc.text), strings.LastIndex(src, tc.text)}[i], tc.text)
				lit, ok := node.(*ast.IntegerLiteral)
				if !ok || lit.Value != tc.text || lit.Base != tc.base || lit.Overflow != tc.overflow {
					t.Fatalf("literal: %#v", node)
				}
			}
		})
	}
}

func TestContractOperationSyntax(t *testing.T) {
	for _, tc := range []struct {
		src   string
		valid bool
	}{
		{"pick = fn(a, -1) a", true},
		{"pick[a, a, -1] = fx(x: a, y: -1) a", true},
		{"pick[t: Bound] = fn(t) t", false},
		{"pick[a, -x] = fn(a) a", false},
		{"pick[a, 1.5] = fn(a) a", false},
		{"pick = fn(-1.5) a", false},
		{"pick = fn(fn(-1) a) a", false},
	} {
		tokens, err := tok.Tokenize([]byte(tc.src), "contract.tup")
		if err != nil {
			t.Fatal(err)
		}
		op, rest, err := ContractFunction(tokens)
		if got := err == nil && rest[0].Type == tok.TokEOF; got != tc.valid || got && op.String() != tc.src {
			t.Errorf("%s: got %v, %v", tc.src, op, err)
		}
	}
}

func TestContractIntegersStayOutOfOrdinarySyntax(t *testing.T) {
	for _, src := range []string{"pick[A, 0] = fn(A) A { it }", "pick = fn(-1) A { it }", "pick[A, -1](x)"} {
		tokens, err := tok.Tokenize([]byte(src), "ordinary.tup")
		if err != nil {
			t.Fatal(err)
		}
		if _, rest, err := FunctionDeclaration(tokens); err == nil && rest[0].Type == tok.TokEOF {
			t.Errorf("unexpected declaration: %s", src)
		}
		if _, rest, err := FunctionCall(tokens); err == nil && rest[0].Type == tok.TokEOF {
			t.Errorf("unexpected call: %s", src)
		}
	}
}
