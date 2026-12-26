package parse

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/source"
	"github.com/rowland/tuppence/tup/tok"
)

// type_declaration = type_declaration_lhs "=" type_declaration_rhs .

func (ctx *parserContext) TypeDeclaration(tokens []tok.Token) (*ast.TypeDeclaration, []tok.Token, error) {
	var lhs *ast.TypeDeclarationLHS
	remainder := tokens
	var err error

	if lhs, remainder, err = ctx.TypeDeclarationLHS(remainder); err != nil {
		return nil, remainder, err
	}

	var found bool
	if remainder, found = AssignOp(remainder); !found {
		return nil, tokens, ErrNoMatch
	}

	var rhs ast.TypeDeclarationRHS
	if rhs, remainder, err = ctx.TypeDeclarationRHS(remainder); err == ErrNoMatch {
		return nil, tokens, ErrNoMatch
	} else if err != nil {
		return nil, remainder, err
	}

	return ctx.newParsedTypeDeclaration(lhs, rhs, tokens, remainder), remainder, nil
}

func (ctx *parserContext) newParsedTypeDeclaration(lhs *ast.TypeDeclarationLHS, rhs ast.TypeDeclarationRHS, tokens, remainder []tok.Token) *ast.TypeDeclaration {
	declaration := ast.NewTypeDeclaration(lhs, rhs)
	switch rhs.(type) {
	case *ast.TypeTuple, *ast.ErrorTuple, *ast.GenericType, *ast.InlineImportTypeReference, *ast.TypeReference, *ast.EnumDeclaration:
		ctx.setTypeSpan(declaration, tokens, remainder)
	}
	return declaration
}

// type_declaration_lhs = annotations type_identifier [ type_parameters ] .

func (ctx *parserContext) TypeDeclarationLHS(tokens []tok.Token) (*ast.TypeDeclarationLHS, []tok.Token, error) {
	annotations, remainder, err := ctx.Annotations(tokens)
	if err != nil {
		return nil, remainder, err
	}

	var name *ast.TypeIdentifier
	if name, remainder, err = ctx.TypeIdentifier(remainder); err != nil {
		return nil, remainder, err
	}

	var typeParameters *ast.TypeParameters
	if typeParameters, remainder, err = ctx.TypeParameters(remainder); err != nil && err != ErrNoMatch {
		return nil, remainder, err
	}

	return ast.NewTypeDeclarationLHS(annotations.Annotations, name, typeParameters), remainder, nil
}

// type_declaration_rhs = nilable_type
//                      | type_tuple
//                      | error_tuple
//                      | dynamic_array
//                      | fixed_size_array
//                      | union_type
//                      | union_declaration
//                      | enum_declaration
//                      | contract_declaration
//                      | generic_type
//                      | type_reference
//                      | inline_import_type_reference .

func (ctx *parserContext) TypeDeclarationRHS(tokens []tok.Token) (ast.TypeDeclarationRHS, []tok.Token, error) {
	if imported, remainder, err := ctx.inlineImportTypeReference(tokens); err != ErrNoMatch {
		return imported, remainder, err
	}

	if nilableType, remainder, err := ctx.NilableType(tokens); err == nil {
		return nilableType, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if tupleType, remainder, err := ctx.TypeTuple(tokens); err == nil {
		return tupleType, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if errorTuple, remainder, err := ctx.ErrorTuple(tokens); err == nil {
		return errorTuple, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if dynamicArray, remainder, err := ctx.DynamicArray(tokens); err == nil {
		return dynamicArray, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if fixedSizeArray, remainder, err := ctx.FixedSizeArray(tokens); err == nil {
		return fixedSizeArray, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if unionType, remainder, err := ctx.UnionType(tokens); err == nil {
		return unionType, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if unionDeclaration, remainder, err := ctx.UnionDeclaration(tokens); err == nil {
		return unionDeclaration, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if enumDeclaration, remainder, err := ctx.EnumDeclaration(tokens); err == nil {
		return enumDeclaration, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if contractDeclaration, remainder, err := ctx.ContractDeclaration(tokens); err == nil {
		return contractDeclaration, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if generic, rest, err := ctx.GenericType(tokens); err != ErrNoMatch {
		return generic, rest, err
	}

	if typeReference, remainder, err := ctx.TypeReference(tokens); err == nil {
		return typeReference, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	return nil, tokens, ErrNoMatch
}

// inline_import_type_reference = import_expression "." type_identifier .
func (ctx *parserContext) inlineImportTypeReference(tokens []tok.Token) (*ast.InlineImportTypeReference, []tok.Token, error) {
	imported, remainder, err := ctx.ImportExpression(tokens)
	if err != nil {
		return nil, remainder, err
	}
	remainder, found := Dot(remainder)
	if !found {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokDot, remainder)
	}
	member, remainder, err := ctx.TypeIdentifier(remainder)
	if err == ErrNoMatch {
		return nil, remainder, ctx.errorExpecting("type identifier", remainder)
	}
	if err != nil {
		return nil, remainder, err
	}
	first := ctx.skipTrivia(tokens)[0]
	ref := ast.NewInlineImportTypeReference(imported, member)
	ref.SetPos(first.File, first.Offset, member.StartOffset+member.Length-first.Offset)
	return ref, remainder, nil
}

// nilable_type = "?" local_type_reference .

func (ctx *parserContext) NilableType(tokens []tok.Token) (*ast.NilableType, []tok.Token, error) {
	remainder := ctx.skipTrivia(tokens)
	if ctx.peek(remainder).Type != tok.TokQuestionMark {
		return nil, tokens, ErrNoMatch
	}
	remainder = remainder[1:]

	localTypeReference, remainder, err := ctx.LocalTypeReference(remainder)
	if err == ErrNoMatch {
		return nil, remainder, ctx.errorExpecting("local type reference", remainder)
	} else if err != nil {
		return nil, remainder, err
	}

	return ast.NewNilableType(localTypeReference), remainder, nil
}

// fallible_type = "!" union_member .

func (ctx *parserContext) FallibleType(tokens []tok.Token) (*ast.FallibleType, []tok.Token, error) {
	remainder := ctx.skipTrivia(tokens)
	if ctx.peek(remainder).Type != tok.TokOpNot {
		return nil, tokens, ErrNoMatch
	}
	remainder = remainder[1:]

	member, remainder, err := ctx.UnionMember(remainder)
	if err == ErrNoMatch {
		return nil, remainder, ctx.errorExpecting("union member", remainder)
	} else if err != nil {
		return nil, remainder, err
	}

	return ast.NewFallibleType(member), remainder, nil
}

// type_parameter = identifier .

func (ctx *parserContext) TypeParameter(tokens []tok.Token) (*ast.TypeParameter, []tok.Token, error) {
	identifier, remainder, err := ctx.Identifier(tokens)
	if err != nil {
		return nil, remainder, err
	}

	return ast.NewTypeParameter(identifier), remainder, nil
}

// type_parameters = "[" (bounded_type_parameter | type_parameter) { "," (bounded_type_parameter | type_parameter) } "]" .

func (ctx *parserContext) TypeParameters(tokens []tok.Token) (*ast.TypeParameters, []tok.Token, error) {
	remainder, found := OpenBracket(tokens)
	if !found {
		return nil, tokens, ErrNoMatch
	}

	var parameters []*ast.TypeParameter
	for {
		bound, remainder2, err := ctx.boundedTypeParameter(remainder)
		var parameter *ast.TypeParameter
		if err == nil {
			parameter = ast.NewTypeParameter(bound.Name)
			parameter.Contract = bound.Contract
		} else if err == ErrNoMatch {
			parameter, remainder2, err = ctx.TypeParameter(remainder)
		}
		if err == ErrNoMatch {
			if len(parameters) == 0 {
				return nil, tokens, ErrNoMatch
			}
			break
		} else if err != nil {
			return nil, remainder2, err
		}

		parameters = append(parameters, parameter)
		remainder = remainder2

		if remainder2, found = Comma(remainder); found {
			remainder = remainder2
			continue
		}
		break
	}

	if remainder, found = CloseBracket(remainder); !found {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokCloseBracket, remainder)
	}

	return ast.NewTypeParameters(parameters), remainder, nil
}

// type_tuple = "type" tuple_type .

func (ctx *parserContext) TypeTuple(tokens []tok.Token) (*ast.TypeTuple, []tok.Token, error) {
	remainder := ctx.skipTrivia(tokens)
	if ctx.peek(remainder).Type != tok.TokKwType {
		return nil, tokens, ErrNoMatch
	}
	remainder = remainder[1:]

	tupleType, remainder, err := ctx.TupleType(remainder)
	if err == ErrNoMatch {
		return nil, remainder, ctx.errorExpecting("tuple type", remainder)
	} else if err != nil {
		return nil, remainder, err
	}

	return ast.NewTypeTuple(tupleType), remainder, nil
}

// error_tuple .

func (ctx *parserContext) ErrorTuple(tokens []tok.Token) (*ast.ErrorTuple, []tok.Token, error) {
	remainder := ctx.skipTrivia(tokens)
	if ctx.peek(remainder).Type != tok.TokKwError {
		return nil, tokens, ErrNoMatch
	}
	remainder = remainder[1:]

	tupleType, remainder, err := ctx.TupleType(remainder)
	if err == ErrNoMatch {
		return nil, remainder, ctx.errorExpecting("tuple type", remainder)
	} else if err != nil {
		return nil, remainder, err
	}

	return ast.NewErrorTuple(tupleType), remainder, nil
}

// dynamic_array = "[" "]" (generic_type | type_reference | array_type | identifier) .

func (ctx *parserContext) DynamicArray(tokens []tok.Token) (*ast.DynamicArrayType, []tok.Token, error) {
	remainder, found := OpenBracket(tokens)
	if !found {
		return nil, tokens, ErrNoMatch
	}

	if remainder, found = CloseBracket(remainder); !found {
		return nil, tokens, ErrNoMatch
	}

	elementType, remainder, err := ctx.ArrayElementType(remainder)
	if err == ErrNoMatch {
		return nil, remainder, ctx.errorExpecting("array element type", remainder)
	} else if err != nil {
		return nil, remainder, err
	}

	array := ast.NewDynamicArrayType(elementType)
	ctx.setTypeSpan(array, tokens, remainder)
	return array, remainder, nil
}

// fixed_size_array .

func (ctx *parserContext) FixedSizeArray(tokens []tok.Token) (*ast.FixedSizeArrayType, []tok.Token, error) {
	remainder, found := OpenBracket(tokens)
	if !found {
		return nil, tokens, ErrNoMatch
	}

	size, remainder, err := ctx.Size(remainder)
	if err == ErrNoMatch {
		if ctx.peek(remainder).Type == tok.TokCloseBracket {
			return nil, tokens, ErrNoMatch
		}
		return nil, remainder, ctx.errorExpecting("array size", remainder)
	} else if err != nil {
		return nil, remainder, err
	}

	if remainder, found = CloseBracket(remainder); !found {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokCloseBracket, remainder)
	}

	elementType, remainder, err := ctx.ArrayElementType(remainder)
	if err == ErrNoMatch {
		return nil, remainder, ctx.errorExpecting("array element type", remainder)
	} else if err != nil {
		return nil, remainder, err
	}

	array := ast.NewFixedSizeArrayType(elementType, size)
	ctx.setTypeSpan(array, tokens, remainder)
	return array, remainder, nil
}

func (ctx *parserContext) setTypeSpan(node interface {
	SetPos(*source.Source, int32, int32)
}, tokens, remainder []tok.Token) {
	first := ctx.skipTrivia(tokens)[0]
	last := tokens[len(tokens)-len(remainder)-1]
	node.SetPos(first.File, first.Offset, last.Offset+last.Length-first.Offset)
}

// union_type = "any"
//            | union_member "|" union_member { "|" union_member } .

func (ctx *parserContext) UnionType(tokens []tok.Token) (*ast.UnionType, []tok.Token, error) {
	remainder := ctx.skipTrivia(tokens)
	if identifier, remainder2, err := ctx.Identifier(remainder); err == nil && identifier.Name == "any" {
		return ast.NewUnionType(nil), remainder2, nil
	}

	first, remainder, err := ctx.UnionMember(tokens)
	if err != nil {
		return nil, remainder, err
	}

	remainder2, found := Pipe(remainder)
	if !found {
		return nil, tokens, ErrNoMatch
	}

	second, remainder, err := ctx.UnionMember(remainder2)
	if err == ErrNoMatch {
		return nil, remainder, ctx.errorExpecting("union member", remainder)
	} else if err != nil {
		return nil, remainder, err
	}

	members := []ast.UnionMemberType{first, second}
	for {
		var found bool
		if remainder, found = Pipe(remainder); !found {
			break
		}

		member, remainder2, err := ctx.UnionMember(remainder)
		if err == ErrNoMatch {
			return nil, remainder2, ctx.errorExpecting("union member", remainder2)
		} else if err != nil {
			return nil, remainder2, err
		}

		members = append(members, member)
		remainder = remainder2
	}

	union := ast.NewUnionType(members)
	ctx.setTypeSpan(union, tokens, remainder)
	return union, remainder, nil
}

// inline_union = "(" union_type ")" .

func (ctx *parserContext) InlineUnion(tokens []tok.Token) (*ast.InlineUnion, []tok.Token, error) {
	remainder, found := OpenParen(tokens)
	if !found {
		return nil, tokens, ErrNoMatch
	}

	unionType, remainder, err := ctx.UnionType(remainder)
	if err == ErrNoMatch {
		return nil, remainder, ctx.errorExpecting("union type", remainder)
	} else if err != nil {
		return nil, remainder, err
	}

	if remainder, found = CloseParen(remainder); !found {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokCloseParen, remainder)
	}

	return ast.NewInlineUnion(unionType), remainder, nil
}

// union_with_error = ( "!" union_member )
//                  | ( union_member { "|" union_member } "|" "error" )
//                  | ( "(" union_member { "|" union_member } "|" "error" ")" ) .

func (ctx *parserContext) UnionWithError(tokens []tok.Token) (*ast.UnionWithError, []tok.Token, error) {
	remainder := ctx.skipTrivia(tokens)
	if ctx.peek(remainder).Type == tok.TokOpNot {
		remainder = remainder[1:]

		member, remainder, err := ctx.UnionMember(remainder)
		if err == ErrNoMatch {
			return nil, remainder, ctx.errorExpecting("union member", remainder)
		} else if err != nil {
			return nil, remainder, err
		}

		return ast.NewUnionWithError([]ast.UnionMemberType{member}, true), remainder, nil
	}

	if remainder, found := OpenParen(tokens); found {
		unionWithError, remainder, err := ctx.unionMembersWithError(remainder)
		if err != nil {
			return nil, remainder, err
		}

		if remainder, found = CloseParen(remainder); !found {
			return nil, remainder, ctx.errorExpectingTokenType(tok.TokCloseParen, remainder)
		}

		return unionWithError, remainder, nil
	}

	return ctx.unionMembersWithError(tokens)
}

func (ctx *parserContext) unionMembersWithError(tokens []tok.Token) (*ast.UnionWithError, []tok.Token, error) {
	first, remainder, err := ctx.UnionMember(tokens)
	if err != nil {
		return nil, remainder, err
	}

	members := []ast.UnionMemberType{first}
	for {
		remainder2, found := Pipe(remainder)
		if !found {
			return nil, tokens, ErrNoMatch
		}

		remainder = remainder2
		remainder2 = ctx.skipTrivia(remainder)
		if ctx.peek(remainder2).Type == tok.TokKwError {
			return ast.NewUnionWithError(members, false), remainder2[1:], nil
		}

		member, remainder2, err := ctx.UnionMember(remainder)
		if err == ErrNoMatch {
			return nil, remainder2, ctx.errorExpecting("union member or error", remainder2)
		} else if err != nil {
			return nil, remainder2, err
		}

		members = append(members, member)
		remainder = remainder2
	}
}

// generic_type = type_reference type_argument_list .

func (ctx *parserContext) GenericType(tokens []tok.Token) (*ast.GenericType, []tok.Token, error) {
	typeReference, remainder, err := ctx.TypeReference(tokens)
	if err != nil {
		return nil, remainder, err
	}

	typeArguments, remainder, err := ctx.TypeArgumentList(remainder)
	if err == ErrNoMatch {
		return nil, tokens, ErrNoMatch
	} else if err != nil {
		return nil, remainder, err
	}

	return ast.NewGenericType(typeReference, typeArguments), remainder, nil
}

// type_argument = type .

func (ctx *parserContext) TypeArgument(tokens []tok.Token) (*ast.TypeArgument, []tok.Token, error) {
	if typeNode, remainder, err := ctx.Type(tokens); err == nil {
		return ast.NewTypeArgument(typeNode), remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	return nil, tokens, ErrNoMatch
}

// type_argument_list = "[" type_argument { "," type_argument } "]" .

func (ctx *parserContext) TypeArgumentList(tokens []tok.Token) (*ast.TypeArgumentList, []tok.Token, error) {
	remainder, found := OpenBracket(tokens)
	if !found {
		return nil, tokens, ErrNoMatch
	}

	first, remainder, err := ctx.TypeArgument(remainder)
	if err == ErrNoMatch {
		return nil, remainder, ctx.errorExpecting("type argument", remainder)
	} else if err != nil {
		return nil, remainder, err
	}

	arguments := []*ast.TypeArgument{first}
	for {
		var found bool
		if remainder, found = Comma(remainder); !found {
			break
		}

		argument, remainder2, err := ctx.TypeArgument(remainder)
		if err == ErrNoMatch {
			return nil, remainder, ctx.errorExpecting("type argument", remainder)
		} else if err != nil {
			return nil, remainder2, err
		}

		arguments = append(arguments, argument)
		remainder = remainder2
	}

	if remainder, found = CloseBracket(remainder); !found {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokCloseBracket, remainder)
	}

	return ast.NewTypeArgumentList(arguments), remainder, nil
}

// return_type = union_with_error
//             | union_declaration_with_error
//             | nilable_type
//             | "error"
//             | type .

func (ctx *parserContext) ReturnType(tokens []tok.Token) (*ast.ReturnType, []tok.Token, error) {
	if unionWithError, remainder, err := ctx.UnionWithError(tokens); err == nil {
		return ast.NewReturnType(unionWithError), remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if unionDeclarationWithError, remainder, err := ctx.UnionDeclarationWithError(tokens); err == nil {
		return ast.NewReturnType(unionDeclarationWithError), remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if nilableType, remainder, err := ctx.NilableType(tokens); err == nil {
		return ast.NewReturnType(nilableType), remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if inferredErrorType, remainder, err := ctx.InferredErrorType(tokens); err == nil {
		return ast.NewReturnType(inferredErrorType), remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if typeNode, remainder, err := ctx.Type(tokens); err == nil {
		return ast.NewReturnType(typeNode), remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	return nil, tokens, ErrNoMatch
}

// inferred_error_type = "error" .

func (ctx *parserContext) InferredErrorType(tokens []tok.Token) (*ast.InferredErrorType, []tok.Token, error) {
	remainder := ctx.skipTrivia(tokens)
	if ctx.peek(remainder).Type != tok.TokKwError {
		return nil, tokens, ErrNoMatch
	}

	return ast.NewInferredErrorType(), remainder[1:], nil
}

// union_declaration = "union" "(" eol union_members ")" .

func (ctx *parserContext) UnionDeclaration(tokens []tok.Token) (*ast.UnionDeclaration, []tok.Token, error) {
	remainder := ctx.skipTrivia(tokens)
	if ctx.peek(remainder).Type != tok.TokKwUnion {
		return nil, tokens, ErrNoMatch
	}
	remainder = remainder[1:]

	var found bool
	if remainder, found = OpenParen(remainder); !found {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokOpenParen, remainder)
	}

	if remainder, found = EOL(remainder); !found {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokEOL, remainder)
	}

	members, remainder, err := ctx.UnionMembers(remainder)
	if err == ErrNoMatch {
		return nil, remainder, ctx.errorExpecting("union members", remainder)
	} else if err != nil {
		return nil, remainder, err
	}

	if remainder, found = CloseParen(remainder); !found {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokCloseParen, remainder)
	}

	return ast.NewUnionDeclaration(members), remainder, nil
}

// union_declaration_with_error = "union" "(" eol
//                              union_member_declaration eol
//                              { union_member_declaration eol }
//                              "error" eol
//                              ")" .

func (ctx *parserContext) UnionDeclarationWithError(tokens []tok.Token) (*ast.UnionDeclarationWithError, []tok.Token, error) {
	remainder := ctx.skipTrivia(tokens)
	if ctx.peek(remainder).Type != tok.TokKwUnion {
		return nil, tokens, ErrNoMatch
	}
	remainder = remainder[1:]

	var found bool
	if remainder, found = OpenParen(remainder); !found {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokOpenParen, remainder)
	}

	if remainder, found = EOL(remainder); !found {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokEOL, remainder)
	}

	members, remainder, err := ctx.UnionMembers(remainder)
	if err == ErrNoMatch {
		return nil, remainder, ctx.errorExpecting("union members", remainder)
	} else if err != nil {
		return nil, remainder, err
	}

	remainder = ctx.skipComments(remainder)
	if ctx.peek(remainder).Type != tok.TokKwError {
		return nil, remainder, ctx.errorExpecting("error", remainder)
	}
	remainder = remainder[1:]

	if remainder, found = EOL(remainder); !found {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokEOL, remainder)
	}

	if remainder, found = CloseParen(remainder); !found {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokCloseParen, remainder)
	}

	return ast.NewUnionDeclarationWithError(members), remainder, nil
}

// enum_declaration = "enum" "(" eol enum_members ")" .

func (ctx *parserContext) EnumDeclaration(tokens []tok.Token) (*ast.EnumDeclaration, []tok.Token, error) {
	remainder := ctx.skipTrivia(tokens)
	if ctx.peek(remainder).Type != tok.TokKwEnum {
		return nil, tokens, ErrNoMatch
	}
	remainder = remainder[1:]

	var found bool
	if remainder, found = OpenParen(remainder); !found {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokOpenParen, remainder)
	}

	if remainder, found = EOL(remainder); !found {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokEOL, remainder)
	}

	members, remainder, err := ctx.EnumMembers(remainder)
	if err == ErrNoMatch {
		return nil, remainder, ctx.errorExpecting("enum members", remainder)
	} else if err != nil {
		return nil, remainder, err
	}

	if remainder, found = CloseParen(remainder); !found {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokCloseParen, remainder)
	}

	return ast.NewEnumDeclaration(members), remainder, nil
}

// contract_declaration = "contract" "(" eol contract_members ")" .

func (ctx *parserContext) ContractDeclaration(tokens []tok.Token) (*ast.ContractDeclaration, []tok.Token, error) {
	remainder := ctx.skipTrivia(tokens)
	if ctx.peek(remainder).Type != tok.TokKwContract {
		return nil, tokens, ErrNoMatch
	}
	remainder = remainder[1:]

	var found bool
	if remainder, found = OpenParen(remainder); !found {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokOpenParen, remainder)
	}

	if remainder, found = EOL(remainder); !found {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokEOL, remainder)
	}

	members, remainder, err := ctx.ContractMembers(remainder)
	if err == ErrNoMatch {
		return nil, remainder, ctx.errorExpecting("contract members", remainder)
	} else if err != nil {
		return nil, remainder, err
	}

	if remainder, found = CloseParen(remainder); !found {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokCloseParen, remainder)
	}

	return ast.NewContractDeclaration(members), remainder, nil
}

// enum_members = enum_member_declaration { eol enum_member_declaration } eol .

func (ctx *parserContext) EnumMembers(tokens []tok.Token) (*ast.EnumMembers, []tok.Token, error) {
	first, remainder, err := ctx.EnumMemberDeclaration(tokens)
	if err != nil {
		return nil, remainder, err
	}

	members := []*ast.EnumMember{first}
	for {
		remainder2, found := EOL(remainder)
		if !found {
			return nil, remainder, ctx.errorExpectingTokenType(tok.TokEOL, remainder)
		}

		next, remainder3, err := ctx.EnumMemberDeclaration(remainder2)
		if err == ErrNoMatch {
			return ast.NewEnumMembers(members), remainder2, nil
		} else if err != nil {
			return nil, remainder3, err
		}

		members = append(members, next)
		remainder = remainder3
	}
}

// enum_member_declaration = annotations identifier [ "=" integer_literal ] .

func (ctx *parserContext) EnumMemberDeclaration(tokens []tok.Token) (*ast.EnumMember, []tok.Token, error) {
	annotations, remainder, err := ctx.Annotations(tokens)
	if err != nil {
		return nil, remainder, err
	}

	name, remainder, err := ctx.Identifier(remainder)
	if err != nil {
		return nil, remainder, err
	}

	var value *ast.IntegerLiteral
	if remainder2, found := AssignOp(remainder); found {
		value, remainder2, err = ctx.IntegerLiteral(remainder2)
		if err == ErrNoMatch {
			return nil, remainder2, ctx.errorExpecting("integer literal", remainder2)
		} else if err != nil {
			return nil, remainder2, err
		}
		remainder = remainder2
	}

	return ast.NewEnumMember(annotations, name, value), remainder, nil
}

// contract_members = contract_member { eol contract_member } eol .

func (ctx *parserContext) ContractMembers(tokens []tok.Token) (*ast.ContractMembers, []tok.Token, error) {
	first, remainder, err := ctx.ContractMember(tokens)
	if err != nil {
		return nil, remainder, err
	}

	members := []ast.ContractMemberNode{first}
	for {
		remainder2, found := EOL(remainder)
		if !found {
			return nil, remainder, ctx.errorExpectingTokenType(tok.TokEOL, remainder)
		}

		next, remainder3, err := ctx.ContractMember(remainder2)
		if err == ErrNoMatch {
			return ast.NewContractMembers(members), remainder2, nil
		} else if err != nil {
			return nil, remainder3, err
		}

		members = append(members, next)
		remainder = remainder3
	}
}

// contract_member = contract_function | contract_field .

func (ctx *parserContext) ContractMember(tokens []tok.Token) (ast.ContractMemberNode, []tok.Token, error) {
	if contractFunction, remainder, err := ctx.ContractFunction(tokens); err == nil {
		return contractFunction, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if contractField, remainder, err := ctx.ContractField(tokens); err == nil {
		return contractField, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	return nil, tokens, ErrNoMatch
}

// contract_function = function_identifier [ contract_selectors ] "=" contract_function_type .
func (ctx *parserContext) ContractFunction(tokens []tok.Token) (*ast.ContractFunction, []tok.Token, error) {
	name, rest, err := ctx.FunctionIdentifier(tokens)
	if err != nil {
		return nil, rest, err
	}
	// The enclosing contract owns the binder. Every bracket entry is a selector.
	selectors, next, err := ctx.bracketParameters(rest, ctx.contractSelector)
	if err == nil {
		ctx.setTypeSpan(selectors, rest, next)
		rest = next
	} else if err != ErrNoMatch {
		return nil, next, err
	}
	lhs := ast.NewFunctionDeclarationLHS(name, selectors)
	ctx.setTypeSpan(lhs, tokens, rest)
	rest, found := AssignOp(rest)
	if !found {
		return nil, tokens, ErrNoMatch
	}
	signature, next, err := ctx.functionType(rest, ctx.contractParameterValue)
	if err == ErrNoMatch {
		return nil, next, ctx.errorExpecting("function type", next)
	} else if err != nil {
		return nil, next, err
	}
	ctx.setTypeSpan(signature, rest, next)
	op := ast.NewContractFunction(lhs, signature)
	ctx.setTypeSpan(op, tokens, next)
	return op, next, nil
}

// contract_selector = function_parameter_type | contract_integer .
func (ctx *parserContext) contractSelector(tokens []tok.Token) (ast.FunctionParameterType, []tok.Token, error) {
	if lit, rest, err := ctx.contractInteger(tokens); err != ErrNoMatch {
		return lit, rest, err
	}
	selector, rest, err := ctx.FunctionParameterType(tokens)
	if err == nil {
		ctx.setSelectorSpan(selector, tokens, rest)
	}
	return selector, rest, err
}

func (ctx *parserContext) contractParameterValue(tokens []tok.Token) (ast.FunctionTypeParameterType, []tok.Token, error) {
	if lit, rest, err := ctx.contractInteger(tokens); err != ErrNoMatch {
		return lit, rest, err
	}
	return ctx.functionTypeParameterValue(tokens)
}

// contract_field = identifier [ "[" type_parameter "]" ] ":" ( nilable_type | type ) .

func (ctx *parserContext) ContractField(tokens []tok.Token) (*ast.ContractField, []tok.Token, error) {
	name, remainder, err := ctx.Identifier(tokens)
	if err != nil {
		return nil, remainder, err
	}

	var typeParameter *ast.TypeParameter
	if remainder2, found := OpenBracket(remainder); found {
		typeParameter, remainder2, err = ctx.TypeParameter(remainder2)
		if err == ErrNoMatch {
			return nil, remainder2, ctx.errorExpecting("type parameter", remainder2)
		} else if err != nil {
			return nil, remainder2, err
		}

		if remainder2, found = CloseBracket(remainder2); !found {
			return nil, remainder2, ctx.errorExpectingTokenType(tok.TokCloseBracket, remainder2)
		}

		remainder = remainder2
	}

	var found bool
	if remainder, found = Colon(remainder); !found {
		return nil, tokens, ErrNoMatch
	}

	fieldType, remainder, err := ctx.ContractFieldType(remainder)
	if err == ErrNoMatch {
		return nil, remainder, ctx.errorExpecting("contract field type", remainder)
	} else if err != nil {
		return nil, remainder, err
	}

	return ast.NewContractField(name, typeParameter, fieldType), remainder, nil
}

// union_member_declaration = annotations named_tuple
//                          | union_member_no_annotations .

func (ctx *parserContext) UnionMemberDeclaration(tokens []tok.Token) (*ast.UnionMemberDeclaration, []tok.Token, error) {
	annotations, remainder, err := ctx.Annotations(tokens)
	if err != nil {
		return nil, remainder, err
	}

	// annotations is optional in the grammar, so introduced named_tuple members
	// may appear with or without annotations. We give that form precedence over
	// union_member_no_annotations so Ok() and Err(a) are treated as introduced
	// members, not as failed existing-type members.
	if namedTuple, remainder, err := ctx.NamedTuple(remainder); err == nil {
		return ast.NewUnionMemberDeclaration(annotations.Annotations, namedTuple), remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if len(annotations.Annotations) > 0 {
		return nil, remainder, ctx.errorExpecting("named tuple", remainder)
	}

	member, remainder, err := ctx.UnionMemberNoAnnotations(remainder)
	if err != nil {
		return nil, remainder, err
	}

	return ast.NewUnionMemberDeclaration(nil, member), remainder, nil
}

// union_members = union_member_declaration { eol union_member_declaration } eol .

func (ctx *parserContext) UnionMembers(tokens []tok.Token) (ast.UnionMembers, []tok.Token, error) {
	first, remainder, err := ctx.UnionMemberDeclaration(tokens)
	if err != nil {
		return nil, remainder, err
	}

	members := ast.UnionMembers{first}
	for {
		remainder2, found := EOL(remainder)
		if !found {
			return nil, remainder, ctx.errorExpectingTokenType(tok.TokEOL, remainder)
		}

		next, remainder3, err := ctx.UnionMemberDeclaration(remainder2)
		if err == ErrNoMatch {
			return members, remainder2, nil
		} else if err != nil {
			return nil, remainder3, err
		}

		members = append(members, next)
		remainder = remainder3
	}
}

// union_member_no_annotations = generic_type
//                             | dynamic_array
//                             | fixed_size_array
//                             | type_reference .

func (ctx *parserContext) UnionMemberNoAnnotations(tokens []tok.Token) (ast.UnionDeclarationMemberType, []tok.Token, error) {
	if genericType, remainder, err := ctx.GenericType(tokens); err == nil {
		return genericType, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if dynamicArray, remainder, err := ctx.DynamicArray(tokens); err == nil {
		return dynamicArray, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if fixedSizeArray, remainder, err := ctx.FixedSizeArray(tokens); err == nil {
		return fixedSizeArray, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if typeReference, remainder, err := ctx.TypeReference(tokens); err == nil {
		return typeReference, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	return nil, tokens, ErrNoMatch
}

// union_member = named_tuple
//              | generic_type
//              | dynamic_array
//              | fixed_size_array
//              | local_type_reference
//              | contract_declaration .
//
// The parser currently implements the already-supported subset: local type
// references, array types, and named tuples.

func (ctx *parserContext) UnionMember(tokens []tok.Token) (ast.UnionMemberType, []tok.Token, error) {
	if namedTuple, remainder, err := ctx.NamedTuple(tokens); err == nil {
		return namedTuple, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if genericType, remainder, err := ctx.GenericType(tokens); err == nil {
		return genericType, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if dynamicArray, remainder, err := ctx.DynamicArray(tokens); err == nil {
		return dynamicArray, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if fixedSizeArray, remainder, err := ctx.FixedSizeArray(tokens); err == nil {
		return fixedSizeArray, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	// local_type_reference = type_reference | identifier .
	// We spell those alternatives out here instead of calling
	// LocalTypeReference(...) so UnionMember(...) can return the narrower
	// UnionMemberType interface directly.
	if typeReference, remainder, err := ctx.TypeReference(tokens); err == nil {
		return typeReference, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if identifier, remainder, err := ctx.Identifier(tokens); err == nil {
		return identifier, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if contractDeclaration, remainder, err := ctx.ContractDeclaration(tokens); err == nil {
		return contractDeclaration, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	return nil, tokens, ErrNoMatch
}

// named_tuple = type_identifier tuple_type .

func (ctx *parserContext) NamedTuple(tokens []tok.Token) (*ast.NamedTuple, []tok.Token, error) {
	typeIdentifier, remainder, err := ctx.TypeIdentifier(tokens)
	if err != nil {
		return nil, remainder, err
	}

	tupleType, remainder, err := ctx.TupleType(remainder)
	if err == ErrNoMatch {
		return nil, tokens, ErrNoMatch
	} else if err != nil {
		return nil, remainder, err
	}

	return ast.NewNamedTuple(typeIdentifier, tupleType), remainder, nil
}

// array_type = fixed_size_array | dynamic_array .

func (ctx *parserContext) ArrayType(tokens []tok.Token) (ast.ArrayElementType, []tok.Token, error) {
	if fixedSizeArray, remainder, err := ctx.FixedSizeArray(tokens); err == nil {
		return fixedSizeArray, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if dynamicArray, remainder, err := ctx.DynamicArray(tokens); err == nil {
		return dynamicArray, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	return nil, tokens, ErrNoMatch
}

func (ctx *parserContext) ArrayElementType(tokens []tok.Token) (ast.ArrayElementType, []tok.Token, error) {
	if g, rest, err := ctx.GenericType(tokens); err == nil {
		return g, rest, nil
	}
	if typeReference, remainder, err := ctx.TypeReference(tokens); err == nil {
		return typeReference, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if arrayType, remainder, err := ctx.ArrayType(tokens); err == nil {
		return arrayType, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}
	if id, rest, err := ctx.Identifier(tokens); err == nil {
		return id, rest, nil
	}
	return nil, tokens, ErrNoMatch
}

// tuple_type = "(" [ labeled_tuple_type_members | tuple_type_members ] ")" .

func (ctx *parserContext) TupleType(tokens []tok.Token) (*ast.TupleType, []tok.Token, error) {
	remainder, found := OpenParen(tokens)
	if !found {
		return nil, tokens, ErrNoMatch
	}

	withSpan := func(members []ast.TupleTypeMemberNode, remainder []tok.Token) *ast.TupleType {
		tuple := ast.NewTupleType(members)
		first := ctx.skipTrivia(tokens)[0]
		last := tokens[len(tokens)-len(remainder)-1]
		tuple.SetPos(first.File, first.Offset, last.Offset+last.Length-first.Offset)
		return tuple
	}
	remainder = ctx.skipTrivia(remainder)
	if remainder, found = CloseParen(remainder); found {
		return withSpan(nil, remainder), remainder, nil
	}

	var members []ast.TupleTypeMemberNode
	var err error
	if members, remainder, err = ctx.LabeledTupleTypeMembers(remainder); err == nil {
		if remainder, found = CloseParen(remainder); !found {
			return nil, remainder, ctx.errorExpectingTokenType(tok.TokCloseParen, remainder)
		}
		return withSpan(members, remainder), remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if members, remainder, err = ctx.TupleTypeMembers(remainder); err != nil {
		return nil, remainder, err
	}

	if remainder, found = CloseParen(remainder); !found {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokCloseParen, remainder)
	}

	return withSpan(members, remainder), remainder, nil
}

// labeled_tuple_type_member = annotations identifier ":" tuple_type_member .

func (ctx *parserContext) LabeledTupleTypeMember(tokens []tok.Token) (*ast.LabeledTupleTypeMember, []tok.Token, error) {
	annotations, remainder, err := ctx.Annotations(tokens)
	if err != nil {
		return nil, remainder, err
	}

	identifier, remainder, err := ctx.Identifier(remainder)
	if err != nil {
		return nil, remainder, err
	}

	var found bool
	if remainder, found = Colon(remainder); !found {
		return nil, tokens, ErrNoMatch
	}

	member, remainder, err := ctx.tupleTypeMember(remainder, true)
	if err != nil {
		return nil, remainder, err
	}

	return ast.NewLabeledTupleTypeMember(annotations, identifier, member.Type, member.Default), remainder, nil
}

// labeled_tuple_type_members = labeled_tuple_type_member { "," labeled_tuple_type_member } .

func (ctx *parserContext) LabeledTupleTypeMembers(tokens []tok.Token) ([]ast.TupleTypeMemberNode, []tok.Token, error) {
	first, remainder, err := ctx.LabeledTupleTypeMember(tokens)
	if err != nil {
		return nil, remainder, err
	}

	members := []ast.TupleTypeMemberNode{first}
	for {
		var found bool
		if remainder, found = Comma(remainder); !found {
			break
		}

		next, remainder2, err := ctx.LabeledTupleTypeMember(remainder)
		if err == ErrNoMatch {
			return nil, remainder2, ctx.errorExpecting("field name", remainder2)
		} else if err != nil {
			return nil, remainder2, err
		}

		members = append(members, next)
		remainder = remainder2
	}

	return members, remainder, nil
}

// tuple_type_member = annotations ( nilable_type
//                                 | type
//                                 | union_type
//                                 | union_declaration
//                                 | constant ) .
//
// The parser currently implements the subset that is already in use elsewhere:
// nilable types, tuple types, local type references, and constants.

func (ctx *parserContext) TupleTypeMember(tokens []tok.Token) (*ast.TupleTypeMember, []tok.Token, error) {
	return ctx.tupleTypeMember(tokens, false)
}

func (ctx *parserContext) tupleTypeMember(tokens []tok.Token, valueAsDefault bool) (*ast.TupleTypeMember, []tok.Token, error) {
	annotations, remainder, err := ctx.Annotations(tokens)
	if err != nil {
		return nil, remainder, err
	}

	var memberType ast.FunctionTypeParameterType
	var defaultValue ast.Expression
	if memberType, defaultValue, remainder, err = ctx.tupleTypeMemberValue(remainder, valueAsDefault); err != nil {
		return nil, remainder, err
	}

	return ast.NewTupleTypeMember(annotations, memberType, defaultValue), remainder, nil
}

// tuple_type_members = tuple_type_member { "," tuple_type_member } .

func (ctx *parserContext) TupleTypeMembers(tokens []tok.Token) ([]ast.TupleTypeMemberNode, []tok.Token, error) {
	first, remainder, err := ctx.TupleTypeMember(tokens)
	if err != nil {
		return nil, remainder, err
	}
	if first.Default != nil {
		return nil, remainder, ctx.errorExpecting("tuple type member type", remainder)
	}

	members := []ast.TupleTypeMemberNode{first}
	for {
		var found bool
		if remainder, found = Comma(remainder); !found {
			break
		}

		next, remainder2, err := ctx.TupleTypeMember(remainder)
		if err == ErrNoMatch {
			return nil, remainder2, ctx.errorExpecting("tuple type member", remainder2)
		} else if err != nil {
			return nil, remainder2, err
		}
		if next.Default != nil {
			return nil, remainder2, ctx.errorExpecting("tuple type member type", remainder2)
		}

		members = append(members, next)
		remainder = remainder2
	}

	return members, remainder, nil
}

func (ctx *parserContext) tupleTypeMemberValue(tokens []tok.Token, valueAsDefault bool) (ast.FunctionTypeParameterType, ast.Expression, []tok.Token, error) {
	if name, r, e := ctx.scopedDefault(tokens); e == nil {
		if valueAsDefault {
			return nil, name, r, nil
		}
		return name, nil, r, nil
	} else if e != ErrNoMatch {
		return nil, nil, r, e
	}
	// A bare applied type here is a field type, not a literal initializer.
	if app, rest, err := ctx.GenericType(tokens); err == nil {
		if _, call := OpenParen(rest); !call {
			return app, nil, rest, nil
		}
	}
	// Try a complete array type before an empty array literal consumes [].
	if array, rest, err := ctx.DynamicArray(tokens); err == nil {
		return array, nil, rest, nil
	}
	if nilableType, remainder, err := ctx.NilableType(tokens); err == nil {
		return nilableType, nil, remainder, nil
	} else if err != ErrNoMatch {
		return nil, nil, remainder, err
	}

	if functionType, remainder, err := ctx.FunctionType(tokens); err == nil {
		return functionType, nil, remainder, nil
	} else if err != ErrNoMatch {
		return nil, nil, remainder, err
	}

	if valueAsDefault {
		if literal, remainder, err := ctx.Literal(tokens); err == nil {
			return nil, literal, remainder, nil
		} else if err != ErrNoMatch {
			return nil, nil, remainder, err
		}
	}

	if tupleType, remainder, err := ctx.TupleType(tokens); err == nil {
		return tupleType, nil, remainder, nil
	} else if err != ErrNoMatch {
		return nil, nil, remainder, err
	}

	if localTypeReference, remainder, err := ctx.LocalTypeReference(tokens); err == nil {
		memberType, ok := any(localTypeReference).(ast.FunctionTypeParameterType)
		if !ok {
			return nil, nil, remainder, ctx.errorExpecting("tuple type member type", remainder)
		}
		return memberType, nil, remainder, nil
	} else if err != ErrNoMatch {
		return nil, nil, remainder, err
	}

	if literal, remainder, err := ctx.Literal(tokens); err == nil {
		if valueAsDefault {
			return nil, literal, remainder, nil
		}
		memberType, ok := any(literal).(ast.FunctionTypeParameterType)
		if !ok {
			return nil, nil, remainder, ctx.errorExpecting("tuple type member type", remainder)
		}
		return memberType, nil, remainder, nil
	} else if err != ErrNoMatch {
		return nil, nil, remainder, err
	}

	return nil, nil, tokens, ErrNoMatch
}

func (ctx *parserContext) ContractFieldType(tokens []tok.Token) (ast.ContractFieldType, []tok.Token, error) {
	if nilableType, remainder, err := ctx.NilableType(tokens); err == nil {
		return nilableType, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if fieldType, remainder, err := ctx.Type(tokens); err == nil {
		return fieldType, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	return nil, tokens, ErrNoMatch
}

func TypeDeclaration(tokens []tok.Token) (*ast.TypeDeclaration, []tok.Token, error) {
	return (&parserContext{}).TypeDeclaration(tokens)
}

func newParsedTypeDeclaration(lhs *ast.TypeDeclarationLHS, rhs ast.TypeDeclarationRHS, tokens, remainder []tok.Token) *ast.TypeDeclaration {
	return (&parserContext{}).newParsedTypeDeclaration(lhs, rhs, tokens, remainder)
}

func TypeDeclarationLHS(tokens []tok.Token) (*ast.TypeDeclarationLHS, []tok.Token, error) {
	return (&parserContext{}).TypeDeclarationLHS(tokens)
}

func TypeDeclarationRHS(tokens []tok.Token) (ast.TypeDeclarationRHS, []tok.Token, error) {
	return (&parserContext{}).TypeDeclarationRHS(tokens)
}

func inlineImportTypeReference(tokens []tok.Token) (*ast.InlineImportTypeReference, []tok.Token, error) {
	return (&parserContext{}).inlineImportTypeReference(tokens)
}

func NilableType(tokens []tok.Token) (*ast.NilableType, []tok.Token, error) {
	return (&parserContext{}).NilableType(tokens)
}

func FallibleType(tokens []tok.Token) (*ast.FallibleType, []tok.Token, error) {
	return (&parserContext{}).FallibleType(tokens)
}

func TypeParameter(tokens []tok.Token) (*ast.TypeParameter, []tok.Token, error) {
	return (&parserContext{}).TypeParameter(tokens)
}

func TypeParameters(tokens []tok.Token) (*ast.TypeParameters, []tok.Token, error) {
	return (&parserContext{}).TypeParameters(tokens)
}

func TypeTuple(tokens []tok.Token) (*ast.TypeTuple, []tok.Token, error) {
	return (&parserContext{}).TypeTuple(tokens)
}

func ErrorTuple(tokens []tok.Token) (*ast.ErrorTuple, []tok.Token, error) {
	return (&parserContext{}).ErrorTuple(tokens)
}

func DynamicArray(tokens []tok.Token) (*ast.DynamicArrayType, []tok.Token, error) {
	return (&parserContext{}).DynamicArray(tokens)
}

func FixedSizeArray(tokens []tok.Token) (*ast.FixedSizeArrayType, []tok.Token, error) {
	return (&parserContext{}).FixedSizeArray(tokens)
}

func setTypeSpan(node interface {
	SetPos(*source.Source, int32, int32)
}, tokens, remainder []tok.Token) {
	(&parserContext{}).setTypeSpan(node, tokens, remainder)
}

func UnionType(tokens []tok.Token) (*ast.UnionType, []tok.Token, error) {
	return (&parserContext{}).UnionType(tokens)
}

func InlineUnion(tokens []tok.Token) (*ast.InlineUnion, []tok.Token, error) {
	return (&parserContext{}).InlineUnion(tokens)
}

func UnionWithError(tokens []tok.Token) (*ast.UnionWithError, []tok.Token, error) {
	return (&parserContext{}).UnionWithError(tokens)
}

func unionMembersWithError(tokens []tok.Token) (*ast.UnionWithError, []tok.Token, error) {
	return (&parserContext{}).unionMembersWithError(tokens)
}

func GenericType(tokens []tok.Token) (*ast.GenericType, []tok.Token, error) {
	return (&parserContext{}).GenericType(tokens)
}

func TypeArgument(tokens []tok.Token) (*ast.TypeArgument, []tok.Token, error) {
	return (&parserContext{}).TypeArgument(tokens)
}

func TypeArgumentList(tokens []tok.Token) (*ast.TypeArgumentList, []tok.Token, error) {
	return (&parserContext{}).TypeArgumentList(tokens)
}

func ReturnType(tokens []tok.Token) (*ast.ReturnType, []tok.Token, error) {
	return (&parserContext{}).ReturnType(tokens)
}

func InferredErrorType(tokens []tok.Token) (*ast.InferredErrorType, []tok.Token, error) {
	return (&parserContext{}).InferredErrorType(tokens)
}

func UnionDeclaration(tokens []tok.Token) (*ast.UnionDeclaration, []tok.Token, error) {
	return (&parserContext{}).UnionDeclaration(tokens)
}

func UnionDeclarationWithError(tokens []tok.Token) (*ast.UnionDeclarationWithError, []tok.Token, error) {
	return (&parserContext{}).UnionDeclarationWithError(tokens)
}

func EnumDeclaration(tokens []tok.Token) (*ast.EnumDeclaration, []tok.Token, error) {
	return (&parserContext{}).EnumDeclaration(tokens)
}

func ContractDeclaration(tokens []tok.Token) (*ast.ContractDeclaration, []tok.Token, error) {
	return (&parserContext{}).ContractDeclaration(tokens)
}

func EnumMembers(tokens []tok.Token) (*ast.EnumMembers, []tok.Token, error) {
	return (&parserContext{}).EnumMembers(tokens)
}

func EnumMemberDeclaration(tokens []tok.Token) (*ast.EnumMember, []tok.Token, error) {
	return (&parserContext{}).EnumMemberDeclaration(tokens)
}

func ContractMembers(tokens []tok.Token) (*ast.ContractMembers, []tok.Token, error) {
	return (&parserContext{}).ContractMembers(tokens)
}

func ContractMember(tokens []tok.Token) (ast.ContractMemberNode, []tok.Token, error) {
	return (&parserContext{}).ContractMember(tokens)
}

func ContractFunction(tokens []tok.Token) (*ast.ContractFunction, []tok.Token, error) {
	return (&parserContext{}).ContractFunction(tokens)
}

func ContractField(tokens []tok.Token) (*ast.ContractField, []tok.Token, error) {
	return (&parserContext{}).ContractField(tokens)
}

func UnionMemberDeclaration(tokens []tok.Token) (*ast.UnionMemberDeclaration, []tok.Token, error) {
	return (&parserContext{}).UnionMemberDeclaration(tokens)
}

func UnionMembers(tokens []tok.Token) (ast.UnionMembers, []tok.Token, error) {
	return (&parserContext{}).UnionMembers(tokens)
}

func UnionMemberNoAnnotations(tokens []tok.Token) (ast.UnionDeclarationMemberType, []tok.Token, error) {
	return (&parserContext{}).UnionMemberNoAnnotations(tokens)
}

func UnionMember(tokens []tok.Token) (ast.UnionMemberType, []tok.Token, error) {
	return (&parserContext{}).UnionMember(tokens)
}

func NamedTuple(tokens []tok.Token) (*ast.NamedTuple, []tok.Token, error) {
	return (&parserContext{}).NamedTuple(tokens)
}

func ArrayType(tokens []tok.Token) (ast.ArrayElementType, []tok.Token, error) {
	return (&parserContext{}).ArrayType(tokens)
}

func ArrayElementType(tokens []tok.Token) (ast.ArrayElementType, []tok.Token, error) {
	return (&parserContext{}).ArrayElementType(tokens)
}

func TupleType(tokens []tok.Token) (*ast.TupleType, []tok.Token, error) {
	return (&parserContext{}).TupleType(tokens)
}

func LabeledTupleTypeMember(tokens []tok.Token) (*ast.LabeledTupleTypeMember, []tok.Token, error) {
	return (&parserContext{}).LabeledTupleTypeMember(tokens)
}

func LabeledTupleTypeMembers(tokens []tok.Token) ([]ast.TupleTypeMemberNode, []tok.Token, error) {
	return (&parserContext{}).LabeledTupleTypeMembers(tokens)
}

func TupleTypeMember(tokens []tok.Token) (*ast.TupleTypeMember, []tok.Token, error) {
	return (&parserContext{}).TupleTypeMember(tokens)
}

func tupleTypeMember(tokens []tok.Token, valueAsDefault bool) (*ast.TupleTypeMember, []tok.Token, error) {
	return (&parserContext{}).tupleTypeMember(tokens, valueAsDefault)
}

func TupleTypeMembers(tokens []tok.Token) ([]ast.TupleTypeMemberNode, []tok.Token, error) {
	return (&parserContext{}).TupleTypeMembers(tokens)
}

func tupleTypeMemberValue(tokens []tok.Token, valueAsDefault bool) (ast.FunctionTypeParameterType, ast.Expression, []tok.Token, error) {
	return (&parserContext{}).tupleTypeMemberValue(tokens, valueAsDefault)
}

func ContractFieldType(tokens []tok.Token) (ast.ContractFieldType, []tok.Token, error) {
	return (&parserContext{}).ContractFieldType(tokens)
}
