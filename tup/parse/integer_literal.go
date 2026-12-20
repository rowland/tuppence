package parse

import (
	"strconv"
	"strings"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
)

// integer_literal = binary_literal
//                 | hexadecimal_literal
//                 | octal_literal
//                 | decimal_literal .

func (ctx *parserContext) IntegerLiteral(tokens []tok.Token) (lit *ast.IntegerLiteral, remainder []tok.Token, err error) {
	binaryLit, remainder, err := ctx.BinaryLiteral(tokens)
	if err == nil {
		return binaryLit, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	hexadecimalLit, remainder, err := ctx.HexadecimalLiteral(tokens)
	if err == nil {
		return hexadecimalLit, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	octalLit, remainder, err := ctx.OctalLiteral(tokens)
	if err == nil {
		return octalLit, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	decimalLit, remainder, err := ctx.DecimalLiteral(tokens)
	if err == nil {
		return decimalLit, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	return nil, tokens, ErrNoMatch
}

// In annotations and contract requirements a minus belongs to the literal.
func (ctx *parserContext) metadataSign(tokens []tok.Token) (tok.Token, []tok.Token) {
	numeric := ctx.skipTrivia(tokens)
	sign := ctx.peek(numeric)
	if sign.Type == tok.TokOpMinus && ctx.peek(numeric[1:]).Type != tok.TokEOL {
		return sign, numeric[1:]
	}
	return sign, numeric
}

// contract_integer = [ "-" ] integer_literal .
func (ctx *parserContext) contractInteger(tokens []tok.Token) (*ast.IntegerLiteral, []tok.Token, error) {
	sign, numeric := ctx.metadataSign(tokens)
	lit, rest, err := ctx.IntegerLiteral(numeric)
	if err == nil {
		setMetadataIntegerValue(lit, sign)
	}
	return lit, rest, err
}

// Parse the signed spelling: the magnitude alone can overflow at MinInt64.
func setMetadataIntegerValue(lit *ast.IntegerLiteral, sign tok.Token) {
	if sign.Type == tok.TokOpMinus {
		lit.Value = "-" + lit.Value
		lit.Length += lit.StartOffset - sign.Offset
		lit.StartOffset = sign.Offset
	}
	base := 0 // Honor explicit 0b, 0o and 0x prefixes.
	if lit.Base == 10 {
		base = 10 // Leading zeros are decimal.
	}
	n, parseErr := strconv.ParseInt(strings.ReplaceAll(lit.Value, "_", ""), base, 64)
	lit.IntegerValue, lit.Overflow = n, parseErr != nil
}

func IntegerLiteral(tokens []tok.Token) (lit *ast.IntegerLiteral, remainder []tok.Token, err error) {
	return (&parserContext{}).IntegerLiteral(tokens)
}
