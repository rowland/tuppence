package parse

import (
	"strconv"
	"strings"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
)

// hexadecimal_literal = "0x" hex_digit { hex_digit | "_" } .
// hex_digit = decimal_digit | "a"-"f" | "A"-"F" .

func (ctx *parserContext) HexadecimalLiteral(tokens []tok.Token) (lit *ast.IntegerLiteral, remainder []tok.Token, err error) {
	remainder = ctx.skipTrivia(tokens)

	t := ctx.peek(remainder)
	if t.Type != tok.TokHexLit {
		return nil, tokens, ErrNoMatch
	} else if t.Invalid {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokHexLit, remainder)
	}

	value := t.Value()
	integerValue, _ := strconv.ParseInt(strings.ReplaceAll(value, "_", ""), 0, 64)
	return ast.NewHexadecimalLiteral(value, integerValue, t.File, t.Offset, t.Length), remainder[1:], nil
}

func HexadecimalLiteral(tokens []tok.Token) (lit *ast.IntegerLiteral, remainder []tok.Token, err error) {
	return (&parserContext{}).HexadecimalLiteral(tokens)
}
