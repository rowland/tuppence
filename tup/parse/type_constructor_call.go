package parse

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
)

// type_constructor_call = type_reference [ type_head_parameters ] "(" [ function_arguments ] ")" [ function_block ] .
//
// Type heads do not accept rest selectors.
// Semantically, brackets here are type arguments when a generic type cannot be
// inferred from arguments or context—not function overload selectors (see
// SPECIFICATION.md § Parameterized types). Overload brackets on constructors
// appear on Type.new via FunctionCall.

func (ctx *parserContext) TypeConstructorCall(tokens []tok.Token) (expr *ast.TypeConstructorCall, remainder []tok.Token, err error) {
	var typeReference *ast.TypeReference
	if typeReference, remainder, err = ctx.TypeReference(tokens); err != nil {
		return nil, remainder, err
	}

	var parameterTypes *ast.FunctionParameterTypes
	if parameterTypes, remainder, err = ctx.typeHeadParameters(remainder); err != nil && err != ErrNoMatch {
		return nil, remainder, err
	}

	var found bool
	if remainder, found = OpenParen(remainder); !found {
		return nil, tokens, ErrNoMatch
	}

	var arguments *ast.FunctionArguments
	if arguments, remainder, err = ctx.FunctionArguments(remainder); err != nil && err != ErrNoMatch {
		return nil, remainder, err
	}

	if remainder, found = CloseParen(remainder); !found {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokCloseParen, remainder)
	}

	var functionBlock *ast.FunctionBlock
	if functionBlock, remainder, err = ctx.optionalFunctionBlock(remainder); err != nil && err != ErrNoMatch {
		return nil, remainder, err
	}

	expr = ast.NewTypeConstructorCall(typeReference, parameterTypes, arguments, functionBlock)
	first := ctx.skipTrivia(tokens)[0]
	last := tokens[len(tokens)-len(remainder)-1]
	expr.SetPos(first.File, first.Offset, last.Offset+last.Length-first.Offset)
	return expr, remainder, nil
}

func TypeConstructorCall(tokens []tok.Token) (expr *ast.TypeConstructorCall, remainder []tok.Token, err error) {
	return (&parserContext{}).TypeConstructorCall(tokens)
}
