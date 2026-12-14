package parse

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
	"testing"
)

func TestBracketCallSyntax(t *testing.T) {
	for _, src := range []string{"digits[n.mod(base)]", "digits[i+1]", "f[i+1](x)", "f[t](x)", "f[Int](x)", "f[Int,Int](x)", "(f[t])(x)", "digits[i+1]!"} {
		t.Run(src, func(t *testing.T) {
			tokens, err := tok.Tokenize([]byte(src), "test.tup")
			if err != nil {
				t.Fatal(err)
			}
			e, rest, err := Expression(tokens)
			if err != nil || len(rest) != 1 || rest[0].Type != tok.TokEOF {
				t.Fatal(err, rest)
			}
			switch src {
			case "digits[n.mod(base)]", "digits[i+1]":
				if _, ok := e.(*ast.IndexedAccess); !ok {
					t.Fatal(e)
				}
			case "digits[i+1]!":
				if _, ok := e.(*ast.SafeIndexedAccess); !ok {
					t.Fatal(e)
				}
			default:
				c := e.(*ast.FunctionCall)
				if (c.BracketIdentifier() != nil) != (src == "f[t](x)") {
					t.Fatal("wrong bracket alternatives", c)
				}
				_, indexed := c.Function.(*ast.IndexedAccess)
				if indexed != (src == "f[i+1](x)" || src == "(f[t])(x)") || indexed != (c.ParameterTypes == nil) {
					t.Fatal(c)
				}
			}
		})
	}
}
