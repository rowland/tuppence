package parse

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
)

// return_expression = "return" [ expression ] .

func (ctx *parserContext) ReturnExpression(tokens []tok.Token) (*ast.ReturnExpression, []tok.Token, error) {
	remainder, expression, matched, err := ctx.keywordOptionalExpression(tokens, tok.TokKwReturn)
	if err != nil {
		return nil, remainder, err
	}
	if !matched {
		return nil, tokens, ErrNoMatch
	}

	ret := ast.NewReturnExpression(expression)
	first := ctx.skipTrivia(tokens)[0]
	// A bare return can consume trailing comments while looking for a payload.
	last := first
	if expression != nil {
		last = tokens[len(tokens)-len(remainder)-1]
	}
	ret.SetPos(first.File, first.Offset, last.Offset+last.Length-first.Offset)
	return ret, remainder, nil
}

func ReturnExpression(tokens []tok.Token) (*ast.ReturnExpression, []tok.Token, error) {
	return (&parserContext{}).ReturnExpression(tokens)
}
