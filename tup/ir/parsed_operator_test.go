package ir

import (
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/tok"
)

func TestLowerParsedAdditionExcludesTrailingComment(t *testing.T) {
	for _, keyword := range []string{"return", "break", "continue"} {
		t.Run(keyword, func(t *testing.T) {
			addition := "a + " + keyword
			tokens, err := tok.Tokenize([]byte(addition+" # trailing\n"), "generic.tup")
			if err != nil {
				t.Fatal(err)
			}
			expr, _, err := parse.Expression(tokens)
			if err != nil {
				t.Fatal(err)
			}
			call, ok := LowerParsedAddition(expr, SourceFileTable{{ID: 1, Path: "generic.tup"}})
			if want := (Span{File: 1, End: uint32(len(addition))}); !ok || call.Origin.Primary != want {
				t.Fatalf("call span = %+v, ok=%t, want %+v", call.Origin.Primary, ok, want)
			}
		})
	}
}

func TestLowerParsedAdditionPreservesOperandsAndSpan(t *testing.T) {
	const text = "double[t] = fn(v: t) t { v  +  v }"
	tokens, err := tok.Tokenize([]byte(text), "generic.tup")
	if err != nil {
		t.Fatal(err)
	}
	function, _, err := parse.FunctionDeclaration(tokens)
	if err != nil {
		t.Fatal(err)
	}
	expr := function.Body.Body.Expression.(*ast.AddSubExpression)
	files := SourceFileTable{{ID: 1, Path: "other.tup"}, {ID: 2, Path: "generic.tup"}}
	call, ok := LowerParsedAddition(expr, files)
	if !ok || call.Name != "add" || call.Arguments != [2]ast.Expression{expr.Left, expr.Right} {
		t.Fatalf("expected the original operands in an add call, got %#v, ok=%t", call, ok)
	}
	const addition = "v  +  v"
	start := uint32(strings.Index(text, addition))
	if want := (Span{File: 2, Start: start, End: start + uint32(len(addition))}); call.Origin.Primary != want {
		t.Fatalf("call span = %+v, want %+v", call.Origin.Primary, want)
	}
	if _, ok := LowerParsedAddition(expr, files[:1]); ok {
		t.Fatal("an unindexed source file must not get a fallback span")
	}
	expr.Operator = ast.OpCheckedAdd
	if _, ok := LowerParsedAddition(expr, files); ok {
		t.Fatal("checked addition must not become ordinary add")
	}
}
