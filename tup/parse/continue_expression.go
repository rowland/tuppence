package parse

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
)

// continue_expression = "continue" [ expression ] .

func (ctx *parserContext) ContinueExpression(tokens []tok.Token) (*ast.ContinueExpression, []tok.Token, error) {
	remainder, expression, matched, err := ctx.keywordOptionalExpression(tokens, tok.TokKwContinue)
	if err != nil {
		return nil, remainder, err
	}
	if !matched {
		return nil, tokens, ErrNoMatch
	}

	return ast.NewContinueExpression(expression), remainder, nil
}

func ContinueExpression(tokens []tok.Token) (*ast.ContinueExpression, []tok.Token, error) {
	return (&parserContext{}).ContinueExpression(tokens)
}
