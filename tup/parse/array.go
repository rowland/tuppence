package parse

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
)

// size = decimal_literal | identifier .

func (ctx *parserContext) Size(tokens []tok.Token) (size ast.Size, remainder []tok.Token, err error) {
	remainder = ctx.skipTrivia(tokens)

	integerLit, remainder2, err := ctx.IntegerLiteral(remainder)
	if err == nil {
		return integerLit, remainder2, nil
	}

	identifier, remainder3, err := ctx.Identifier(remainder)
	if err == nil {
		return identifier, remainder3, nil
	}

	return nil, tokens, ErrNoMatch
}

// array_literal = fixed_size_array array_initializer
//               | type_reference array_initializer
//               | "[" [ array_members ] "]" .

func (ctx *parserContext) ArrayLiteral(tokens []tok.Token) (arr *ast.ArrayLiteral, remainder []tok.Token, err error) {
	defer func() {
		if arr != nil && err == nil {
			first := ctx.skipTrivia(tokens)[0]
			last := tokens[len(tokens)-len(remainder)-1]
			arr.SetPos(first.File, first.Offset, last.Offset+last.Length-first.Offset)
		}
	}()
	remainder = ctx.skipTrivia(tokens)

	if fixedSizeArray, remainder2, fixedErr := ctx.fixedSizeArrayLiteralType(remainder); fixedErr == nil {
		if arr, remainder, err := ctx.arrayLiteralWithType(fixedSizeArray, remainder2); err == nil {
			return arr, remainder, nil
		} else if err != ErrNoMatch {
			return nil, remainder, err
		}
	} else if fixedErr != ErrNoMatch {
		return nil, remainder2, fixedErr
	}

	if typeReference, remainder2, typeErr := ctx.TypeReference(remainder); typeErr == nil {
		if arr, remainder, err = ctx.arrayLiteralWithType(typeReference, remainder2); err == nil {
			return arr, remainder, nil
		} else if err != ErrNoMatch {
			return nil, remainder, err
		}
	} else if typeErr != ErrNoMatch {
		return nil, remainder2, typeErr
	}

	var found bool
	if remainder, found = OpenBracket(remainder); !found {
		return nil, tokens, ErrNoMatch
	}

	var arrayMembers []ast.Expression
	if arrayMembers, remainder, err = ctx.ArrayMembers(remainder); err != nil {
		return nil, remainder, err
	}

	remainder = ctx.skipTrivia(remainder)
	if remainder, found = CloseBracket(remainder); !found {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokCloseBracket, remainder)
	}

	return ast.NewArrayLiteral(nil, arrayMembers, nil), remainder, nil
}

// array_members = expression { "," expression } [ "," ] .

func (ctx *parserContext) ArrayMembers(tokens []tok.Token) (members []ast.Expression, remainder []tok.Token, err error) {
	remainder = ctx.skipTrivia(tokens)

	for {
		var expression ast.Expression
		if expression, remainder, err = ctx.nested().Expression(remainder); err != nil {
			if err != ErrNoMatch {
				return nil, remainder, err
			}
			break
		}
		members = append(members, expression)

		var found bool
		if remainder, found = Comma(remainder); !found {
			break
		}
	}

	remainder, _ = Comma(remainder)

	return members, remainder, nil
}

func (ctx *parserContext) arrayLiteralWithType(arrayType ast.ArrayLiteralType, tokens []tok.Token) (arr *ast.ArrayLiteral, remainder []tok.Token, err error) {
	if functionBlock, remainder2, blockErr := ctx.FunctionBlock(tokens); blockErr == nil {
		return ast.NewArrayLiteral(arrayType, nil, functionBlock), remainder2, nil
	} else if blockErr != ErrNoMatch {
		return nil, remainder2, blockErr
	}

	var found bool
	if remainder, found = OpenBracket(tokens); !found {
		return nil, tokens, ErrNoMatch
	}

	var arrayMembers []ast.Expression
	if arrayMembers, remainder, err = ctx.ArrayMembers(remainder); err != nil {
		return nil, remainder, err
	}

	remainder = ctx.skipTrivia(remainder)
	if remainder, found = CloseBracket(remainder); !found {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokCloseBracket, remainder)
	}

	return ast.NewArrayLiteral(arrayType, arrayMembers, nil), remainder, nil
}

// fixed_size_array but parsed conservatively so plain array literals like [1, 2, 3]
// do not get consumed as malformed fixed-size array prefixes.

func (ctx *parserContext) fixedSizeArrayLiteralType(tokens []tok.Token) (*ast.FixedSizeArrayType, []tok.Token, error) {
	remainder, found := OpenBracket(tokens)
	if !found {
		return nil, tokens, ErrNoMatch
	}

	size, remainder, err := ctx.Size(remainder)
	if err != nil {
		return nil, tokens, ErrNoMatch
	}

	if remainder, found = CloseBracket(remainder); !found {
		return nil, tokens, ErrNoMatch
	}

	// In [4]Small[x], Small[x] looks like a generic type. Only consume
	// generic arguments if another initializer follows, as in [4]Box[t][x].
	elementStart := remainder
	elementType, remainder, err := ctx.ArrayElementType(remainder)
	if err != nil {
		return nil, tokens, ErrNoMatch
	}

	if _, generic := elementType.(*ast.GenericType); generic {
		if _, bracket := OpenBracket(remainder); !bracket {
			if _, block := OpenBrace(remainder); !block {
				if ref, rest, e := ctx.TypeReference(elementStart); e == nil {
					elementType, remainder = ref, rest
				}
			}
		}
	}
	return ast.NewFixedSizeArrayType(elementType, size), remainder, nil
}

func Size(tokens []tok.Token) (size ast.Size, remainder []tok.Token, err error) {
	return (&parserContext{}).Size(tokens)
}

func ArrayLiteral(tokens []tok.Token) (arr *ast.ArrayLiteral, remainder []tok.Token, err error) {
	return (&parserContext{}).ArrayLiteral(tokens)
}

func ArrayMembers(tokens []tok.Token) (members []ast.Expression, remainder []tok.Token, err error) {
	return (&parserContext{}).ArrayMembers(tokens)
}

func arrayLiteralWithType(arrayType ast.ArrayLiteralType, tokens []tok.Token) (arr *ast.ArrayLiteral, remainder []tok.Token, err error) {
	return (&parserContext{}).arrayLiteralWithType(arrayType, tokens)
}

func fixedSizeArrayLiteralType(tokens []tok.Token) (*ast.FixedSizeArrayType, []tok.Token, error) {
	return (&parserContext{}).fixedSizeArrayLiteralType(tokens)
}
