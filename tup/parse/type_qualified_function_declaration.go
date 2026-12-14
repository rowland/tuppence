package parse

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
)

// type_qualified_function_declaration = annotations type_identifier "." function_declaration_lhs "=" function_declaration_type block .

func (ctx *parserContext) TypeQualifiedFunctionDeclaration(tokens []tok.Token) (*ast.TypeQualifiedFunctionDeclaration, []tok.Token, error) {
	annotations, remainder, err := ctx.Annotations(tokens)
	if err != nil {
		return nil, remainder, err
	}

	typeName, remainder, err := ctx.TypeIdentifier(remainder)
	if err != nil {
		return nil, remainder, err
	}

	var found bool
	if remainder, found = Dot(remainder); !found {
		return nil, tokens, ErrNoMatch
	}

	lhs, remainder, err := ctx.FunctionDeclarationLHS(remainder)
	if err != nil {
		return nil, remainder, err
	}

	if remainder, found = AssignOp(remainder); !found {
		return nil, tokens, ErrNoMatch
	}

	functionType, remainder, err := ctx.FunctionDeclarationType(remainder)
	if err != nil {
		return nil, remainder, err
	}

	body, remainder, err := ctx.Block(remainder)
	if err != nil {
		return nil, remainder, err
	}

	declaration := ast.NewFunctionDeclaration(annotations.Annotations, lhs, functionType, body)
	first := ctx.skipTrivia(tokens)[0]
	last := tokens[len(tokens)-len(remainder)-1]
	declaration.SetPos(first.File, first.Offset, last.Offset+last.Length-first.Offset)
	return ast.NewTypeQualifiedFunctionDeclaration(
		typeName,
		declaration,
	), remainder, nil
}

func TypeQualifiedFunctionDeclaration(tokens []tok.Token) (*ast.TypeQualifiedFunctionDeclaration, []tok.Token, error) {
	return (&parserContext{}).TypeQualifiedFunctionDeclaration(tokens)
}
