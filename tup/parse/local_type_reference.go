package parse

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
)

// local_type_reference = type_reference | identifier .

func (ctx *parserContext) LocalTypeReference(tokens []tok.Token) (item ast.LocalTypeReference, remainder []tok.Token, err error) {
	var typeReference *ast.TypeReference
	if typeReference, remainder, err = ctx.TypeReference(tokens); err == nil {
		return typeReference, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	var identifier *ast.Identifier
	if identifier, remainder, err = ctx.Identifier(tokens); err == nil {
		return identifier, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	return nil, tokens, ErrNoMatch
}

func LocalTypeReference(tokens []tok.Token) (item ast.LocalTypeReference, remainder []tok.Token, err error) {
	return (&parserContext{}).LocalTypeReference(tokens)
}
