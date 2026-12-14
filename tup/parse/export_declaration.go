package parse

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
)

// export_assignment = assignment_lhs ":" expression .

func (ctx *parserContext) ExportAssignment(tokens []tok.Token) (*ast.ExportAssignment, []tok.Token, error) {
	lhs, remainder, err := ctx.AssignmentLHS(tokens)
	if err != nil {
		return nil, remainder, err
	}

	var found bool
	if remainder, found = Colon(remainder); !found {
		return nil, tokens, ErrNoMatch
	}

	expression, remainder, err := ctx.Expression(remainder)
	if err != nil {
		return nil, remainder, err
	}

	return ast.NewExportAssignment(*ast.NewAssignment(lhs, ast.Immutable, expression)), remainder, nil
}

// export_function_declaration = annotations function_declaration_lhs ":" function_declaration_type block .

func (ctx *parserContext) ExportFunctionDeclaration(tokens []tok.Token) (*ast.ExportFunctionDeclaration, []tok.Token, error) {
	annotations, remainder, err := ctx.Annotations(tokens)
	if err != nil {
		return nil, remainder, err
	}

	lhs, remainder, err := ctx.FunctionDeclarationLHS(remainder)
	if err != nil {
		return nil, remainder, err
	}

	var found bool
	if remainder, found = Colon(remainder); !found {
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
	return ast.NewExportFunctionDeclaration(declaration), remainder, nil
}

// export_function_type_declaration = function_type_declaration_lhs ":" function_type .

func (ctx *parserContext) ExportFunctionTypeDeclaration(tokens []tok.Token) (*ast.ExportFunctionTypeDeclaration, []tok.Token, error) {
	name, parameterTypes, remainder, err := ctx.FunctionTypeDeclarationLHS(tokens)
	if err != nil {
		return nil, remainder, err
	}

	var found bool
	if remainder, found = Colon(remainder); !found {
		return nil, tokens, ErrNoMatch
	}

	functionType, remainder, err := ctx.FunctionType(remainder)
	if err == ErrNoMatch {
		return nil, tokens, ErrNoMatch
	} else if err != nil {
		return nil, remainder, err
	}

	return ast.NewExportFunctionTypeDeclaration(
		ast.NewFunctionTypeDeclaration(name, parameterTypes, functionType),
	), remainder, nil
}

// export_type_declaration = type_declaration_lhs ":" type_declaration_rhs .

func (ctx *parserContext) ExportTypeDeclaration(tokens []tok.Token) (*ast.ExportTypeDeclaration, []tok.Token, error) {
	lhs, remainder, err := ctx.TypeDeclarationLHS(tokens)
	if err != nil {
		return nil, remainder, err
	}

	var found bool
	if remainder, found = Colon(remainder); !found {
		return nil, tokens, ErrNoMatch
	}

	rhs, remainder, err := ctx.TypeDeclarationRHS(remainder)
	if err == ErrNoMatch {
		return nil, remainder, ctx.errorExpecting("type declaration right-hand side", remainder)
	} else if err != nil {
		return nil, remainder, err
	}

	return ast.NewExportTypeDeclaration(*ctx.newParsedTypeDeclaration(lhs, rhs, tokens, remainder)), remainder, nil
}

// export_type_qualified_declaration = type_identifier "." identifier ":" expression .

func (ctx *parserContext) ExportTypeQualifiedDeclaration(tokens []tok.Token) (*ast.ExportTypeQualifiedDeclaration, []tok.Token, error) {
	typeName, remainder, err := ctx.TypeIdentifier(tokens)
	if err != nil {
		return nil, remainder, err
	}

	var found bool
	if remainder, found = Dot(remainder); !found {
		return nil, tokens, ErrNoMatch
	}

	name, remainder, err := ctx.Identifier(remainder)
	if err != nil {
		return nil, remainder, err
	}

	if remainder, found = Colon(remainder); !found {
		return nil, tokens, ErrNoMatch
	}

	expression, remainder, err := ctx.Expression(remainder)
	if err != nil {
		return nil, remainder, err
	}

	return ast.NewExportTypeQualifiedDeclaration(
		ast.NewTypeQualifiedDeclaration(
			typeName,
			ast.NewAssignment(
				ast.NewOrdinalAssignmentLHS([]*ast.Identifier{name}, nil),
				ast.Immutable,
				expression,
			),
		),
	), remainder, nil
}

// export_type_qualified_function_declaration = annotations type_identifier "." function_declaration_lhs ":" function_declaration_type block .

func (ctx *parserContext) ExportTypeQualifiedFunctionDeclaration(tokens []tok.Token) (*ast.ExportTypeQualifiedFunctionDeclaration, []tok.Token, error) {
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

	if remainder, found = Colon(remainder); !found {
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
	return ast.NewExportTypeQualifiedFunctionDeclaration(
		ast.NewTypeQualifiedFunctionDeclaration(
			typeName,
			declaration,
		),
	), remainder, nil
}

// export_declaration = ( export_type_qualified_function_declaration
// 	                    | export_type_qualified_declaration
// 	                    | export_function_type_declaration
// 	                    | export_type_declaration
// 	                    | export_function_declaration
// 	                    | export_assignment ) .

func (ctx *parserContext) ExportDeclaration(tokens []tok.Token) (ast.ExportDeclaration, []tok.Token, error) {
	if declaration, remainder, err := ctx.ExportTypeQualifiedFunctionDeclaration(tokens); err == nil {
		return declaration, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if declaration, remainder, err := ctx.ExportTypeQualifiedDeclaration(tokens); err == nil {
		return declaration, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if declaration, remainder, err := ctx.ExportFunctionTypeDeclaration(tokens); err == nil {
		return declaration, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if declaration, remainder, err := ctx.ExportTypeDeclaration(tokens); err == nil {
		return declaration, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if declaration, remainder, err := ctx.ExportFunctionDeclaration(tokens); err == nil {
		return declaration, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if declaration, remainder, err := ctx.ExportAssignment(tokens); err == nil {
		return declaration, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	return nil, nil, ctx.errorExpecting("export declaration", tokens)
}

func ExportAssignment(tokens []tok.Token) (*ast.ExportAssignment, []tok.Token, error) {
	return (&parserContext{}).ExportAssignment(tokens)
}

func ExportFunctionDeclaration(tokens []tok.Token) (*ast.ExportFunctionDeclaration, []tok.Token, error) {
	return (&parserContext{}).ExportFunctionDeclaration(tokens)
}

func ExportFunctionTypeDeclaration(tokens []tok.Token) (*ast.ExportFunctionTypeDeclaration, []tok.Token, error) {
	return (&parserContext{}).ExportFunctionTypeDeclaration(tokens)
}

func ExportTypeDeclaration(tokens []tok.Token) (*ast.ExportTypeDeclaration, []tok.Token, error) {
	return (&parserContext{}).ExportTypeDeclaration(tokens)
}

func ExportTypeQualifiedDeclaration(tokens []tok.Token) (*ast.ExportTypeQualifiedDeclaration, []tok.Token, error) {
	return (&parserContext{}).ExportTypeQualifiedDeclaration(tokens)
}

func ExportTypeQualifiedFunctionDeclaration(tokens []tok.Token) (*ast.ExportTypeQualifiedFunctionDeclaration, []tok.Token, error) {
	return (&parserContext{}).ExportTypeQualifiedFunctionDeclaration(tokens)
}

func ExportDeclaration(tokens []tok.Token) (ast.ExportDeclaration, []tok.Token, error) {
	return (&parserContext{}).ExportDeclaration(tokens)
}
