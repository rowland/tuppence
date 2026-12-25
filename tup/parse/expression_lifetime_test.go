package parse

import (
	"github.com/rowland/tuppence/tup/tok"
	"testing"
)

func TestExpressionMemoPanicCleanup(t *testing.T) {
	tokens, err := tok.Tokenize([]byte("x"), "panic.tup")
	if err != nil {
		t.Fatal(err)
	}
	tokens[0].File = nil // malformed token forces a panic inside the real parser
	ctx := &parserContext{}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("expected parser panic")
			}
		}()
		_, _, _ = ctx.Expression(tokens)
	}()
	if ctx.expressions != nil {
		t.Fatal("expression cache survived panic")
	}
}

func TestMultilineRestoresOuterExpressionCache(t *testing.T) {
	tokens, err := tok.Tokenize([]byte("```\n  \\(```\n    \\(x)\n    ```)\n```"), "nested.tup")
	if err != nil {
		t.Fatal(err)
	}
	ctx := &parserContext{expressions: make(map[rangeKey]expressionResult)}
	key := rangeKey{&tokens[0], len(tokens), cap(tokens), false}
	ctx.expressions[key] = expressionResult{}
	_, rest, err := ctx.MultiLineStringLiteral(tokens)
	if err != nil || len(rest) != 1 {
		t.Fatalf("parse: %v, %v", rest, err)
	}
	if len(ctx.expressions) != 1 {
		t.Fatalf("outer cache replaced or polluted: %d entries", len(ctx.expressions))
	}
	if _, ok := ctx.expressions[key]; !ok {
		t.Fatal("outer cache not restored")
	}
}
