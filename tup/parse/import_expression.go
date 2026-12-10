package parse

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
)

// import_expression = "import" "(" string_literal ")" .

func (ctx *parserContext) ImportExpression(tokens []tok.Token) (expr *ast.ImportExpression, remainder []tok.Token, err error) {
	remainder = ctx.skipTrivia(tokens)

	if ctx.peek(remainder).Type != tok.TokKwImport {
		return nil, tokens, ErrNoMatch
	}
	remainder = remainder[1:]

	var found bool
	if remainder, found = OpenParen(remainder); !found {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokOpenParen, remainder)
	}

	var path *ast.StringLiteral
	if path, remainder, err = ctx.StringLiteral(remainder); err == ErrNoMatch {
		return nil, remainder, ctx.errorExpecting("string literal", remainder)
	} else if err != nil {
		return nil, remainder, err
	}

	if remainder, found = CloseParen(remainder); !found {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokCloseParen, remainder)
	}

	return ast.NewImportExpression(path), remainder, nil
}

func ImportExpression(tokens []tok.Token) (expr *ast.ImportExpression, remainder []tok.Token, err error) {
	return (&parserContext{}).ImportExpression(tokens)
}
