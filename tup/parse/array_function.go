package parse

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
)

// array_function_call = "array" "(" type_identifier [ "," expression ] ")" [ function_block ] .

func (ctx *parserContext) ArrayFunctionCall(tokens []tok.Token) (expr *ast.ArrayFunctionCall, remainder []tok.Token, err error) {
	remainder = ctx.skipTrivia(tokens)

	if ctx.peek(remainder).Type != tok.TokKwArray {
		return nil, tokens, ErrNoMatch
	}
	remainder = remainder[1:]

	var found bool
	if remainder, found = OpenParen(remainder); !found {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokOpenParen, remainder)
	}

	var typeArg *ast.TypeIdentifier
	if typeArg, remainder, err = ctx.TypeIdentifier(remainder); err != nil {
		return nil, remainder, err
	}

	var sizeArg ast.Expression
	if remainder2, found := Comma(remainder); found {
		if sizeArg, remainder, err = ctx.nested().Expression(remainder2); err != nil {
			return nil, remainder, err
		}
	}

	if remainder, found = CloseParen(remainder); !found {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokCloseParen, remainder)
	}

	expr = ast.NewArrayFunctionCall(typeArg, sizeArg)
	if block, rest, blockErr := ctx.optionalFunctionBlock(remainder); blockErr == nil {
		expr.Initializer = block
		remainder = rest
	} else if blockErr != ErrNoMatch {
		return nil, rest, blockErr
	}
	first := ctx.skipTrivia(tokens)[0]
	last := tokens[len(tokens)-len(remainder)-1]
	expr.SetPos(first.File, first.Offset, last.Offset+last.Length-first.Offset)
	return expr, remainder, nil
}

func ArrayFunctionCall(tokens []tok.Token) (expr *ast.ArrayFunctionCall, remainder []tok.Token, err error) {
	return (&parserContext{}).ArrayFunctionCall(tokens)
}
