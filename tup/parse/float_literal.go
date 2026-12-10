package parse

import (
	"strconv"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
)

func (ctx *parserContext) FloatLiteral(tokens []tok.Token) (lit *ast.FloatLiteral, remainder []tok.Token, err error) {
	remainder = ctx.skipTrivia(tokens)

	t := ctx.peek(remainder)
	if t.Type != tok.TokFloatLit {
		return nil, tokens, ErrNoMatch
	} else if t.Invalid {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokFloatLit, remainder)
	}

	value := t.Value()
	floatValue, _ := strconv.ParseFloat(value, 64)
	return ast.NewFloatLiteral(value, floatValue, t.File, t.Offset, t.Length), remainder[1:], nil
}

func FloatLiteral(tokens []tok.Token) (lit *ast.FloatLiteral, remainder []tok.Token, err error) {
	return (&parserContext{}).FloatLiteral(tokens)
}
