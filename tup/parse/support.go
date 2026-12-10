package parse

import (
	"slices"

	"github.com/rowland/tuppence/tup/tok"
)

func (ctx *parserContext) peek(tokens []tok.Token) tok.Token {
	if len(tokens) == 0 {
		return tok.Token{Type: tok.TokEOF}
	}
	return tokens[0]
}

func (ctx *parserContext) skip(tokens []tok.Token, tokenTypes ...tok.TokenType) []tok.Token {
	for len(tokens) > 0 && slices.Contains(tokenTypes, tokens[0].Type) {
		tokens = tokens[1:]
	}
	return tokens
}

func (ctx *parserContext) skipComments(tokens []tok.Token) []tok.Token {
	return ctx.skip(tokens, tok.TokComment)
}

func (ctx *parserContext) skipTrivia(tokens []tok.Token) []tok.Token {
	return ctx.skip(tokens, tok.TokComment, tok.TokEOL)
}

func peek(tokens []tok.Token) tok.Token { return (&parserContext{}).peek(tokens) }

func skip(tokens []tok.Token, tokenTypes ...tok.TokenType) []tok.Token {
	return (&parserContext{}).skip(tokens, tokenTypes...)
}

func skipComments(tokens []tok.Token) []tok.Token { return (&parserContext{}).skipComments(tokens) }

func skipTrivia(tokens []tok.Token) []tok.Token { return (&parserContext{}).skipTrivia(tokens) }
