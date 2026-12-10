package parse

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
)

// meta_expression = "$" labeled_tuple .

func (ctx *parserContext) MetaExpression(tokens []tok.Token) (expr *ast.MetaExpression, remainder []tok.Token, err error) {
	remainder = ctx.skipTrivia(tokens)

	var found bool
	if remainder, found = Dollar(remainder); !found {
		return nil, tokens, ErrNoMatch
	}

	if remainder, found = OpenParen(remainder); !found {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokOpenParen, remainder)
	}

	keyValues := make(map[string]ast.Node)
	for {
		if ctx.numericArgumentLabel(remainder) {
			return nil, remainder, ctx.errorExpecting("identifier as meta expression key", remainder)
		}
		var arg *ast.LabeledArgument
		if arg, remainder, err = ctx.LabeledArgument(remainder); err == ErrNoMatch {
			return nil, remainder, ctx.errorExpecting("labeled argument", remainder)
		} else if err != nil {
			return nil, remainder, err
		}
		keyValues[arg.Identifier.Name] = arg.Argument
		var comma bool
		remainder, comma = Comma(remainder)
		next := ctx.skipTrivia(remainder)
		if !comma || (len(next) > 0 && next[0].Type == tok.TokCloseParen) {
			break
		}
	}

	if remainder, found = CloseParen(remainder); !found {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokCloseParen, remainder)
	}

	return ast.NewMetaExpression(keyValues), remainder, nil
}

func MetaExpression(tokens []tok.Token) (expr *ast.MetaExpression, remainder []tok.Token, err error) {
	return (&parserContext{}).MetaExpression(tokens)
}
