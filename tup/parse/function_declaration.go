package parse

import (
	"unicode"
	"unicode/utf8"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/source"
	"github.com/rowland/tuppence/tup/tok"
)

// function_declaration = annotations function_declaration_lhs "=" function_declaration_type block .

func (ctx *parserContext) FunctionDeclaration(tokens []tok.Token) (*ast.FunctionDeclaration, []tok.Token, error) {
	annotations, remainder, err := ctx.Annotations(tokens)
	if err != nil {
		return nil, remainder, err
	}

	lhs, remainder, err := ctx.FunctionDeclarationLHS(remainder)
	if err != nil {
		return nil, remainder, err
	}

	var found bool
	if remainder, found = AssignOp(remainder); !found {
		return nil, tokens, ErrNoMatch
	}

	functionType, remainder, err := ctx.FunctionDeclarationType(remainder)
	if err != nil {
		return nil, remainder, err
	}

	body, remainder, err := ctx.Block(remainder)
	if err == ErrNoMatch {
		return nil, remainder, ctx.errorExpecting("function body", remainder)
	}
	if err != nil {
		return nil, remainder, err
	}

	declaration := ast.NewFunctionDeclaration(annotations.Annotations, lhs, functionType, body)
	first := ctx.skipTrivia(tokens)[0]
	last := tokens[len(tokens)-len(remainder)-1]
	declaration.SetPos(first.File, first.Offset, last.Offset+last.Length-first.Offset)
	return declaration, remainder, nil
}

// function_declaration_lhs = function_identifier [ bounded_type_parameter_list | function_parameter_types ] .

func (ctx *parserContext) FunctionDeclarationLHS(tokens []tok.Token) (*ast.FunctionDeclarationLHS, []tok.Token, error) {
	name, remainder, err := ctx.FunctionIdentifier(tokens)
	if err != nil {
		return nil, remainder, err
	}
	parameterTypes, bound, remainder, err := ctx.declarationParameterTypes(remainder)
	if err != nil && err != ErrNoMatch {
		return nil, remainder, err
	}

	lhs := ast.NewFunctionDeclarationLHS(name, parameterTypes)
	lhs.BoundedTypeParameter = bound
	return lhs, remainder, nil
}

// Keep the binder out of the positional selectors, wherever it was written.
func (ctx *parserContext) declarationParameterTypes(tokens []tok.Token) (*ast.FunctionParameterTypes, *ast.BoundedTypeParameter, []tok.Token, error) {
	rest, ok := OpenBracket(tokens)
	if !ok {
		return nil, nil, tokens, ErrNoMatch
	}
	var selectors []ast.FunctionParameterType
	var bound *ast.BoundedTypeParameter
	var bareBinderTokens []tok.Token
	for {
		entryTokens := rest
		entry, next, err := ctx.boundedTypeParameter(rest)
		switch err {
		case nil:
			if bound != nil {
				return nil, nil, entryTokens, ctx.errorExpecting("only one constrained type parameter", ctx.skipTrivia(entryTokens))
			}
			entry.SelectorOffset = len(selectors)
			bound, rest = entry, next
		case ErrNoMatch:
			selector, next, err := ctx.FunctionParameterType(rest)
			if err == ErrNoMatch && bound != nil {
				return nil, nil, rest, ctx.errorExpecting("overload selector", ctx.skipTrivia(rest))
			}
			if err != nil {
				return nil, nil, next, err
			}
			if _, bare := selector.(*ast.Identifier); bare && bareBinderTokens == nil {
				bareBinderTokens = entryTokens
			}
			// Composite selectors do not carry a span from their type parser.
			// Record it here for declaration diagnostics without touching call syntax.
			if positioned, ok := selector.(interface {
				SetPos(*source.Source, int32, int32)
			}); ok && selector.Pos().Line == 0 {
				first := ctx.skipTrivia(rest)[0]
				last := rest[len(rest)-len(next)-1]
				positioned.SetPos(first.File, first.Offset, last.Offset+last.Length-first.Offset)
			}
			selectors, rest = append(selectors, selector), next
		default:
			return nil, nil, next, err
		}
		if rest, ok = Comma(rest); !ok {
			break
		}
	}
	if bound != nil && bareBinderTokens != nil {
		return nil, nil, bareBinderTokens, ctx.errorExpecting("an overload selector alongside a constrained type parameter", ctx.skipTrivia(bareBinderTokens))
	}
	if rest, ok = CloseBracket(rest); !ok {
		return nil, nil, rest, ctx.errorExpectingTokenType(tok.TokCloseBracket, rest)
	}
	if bound != nil {
		if ref := selectorBinderReferenceIn(ctx, selectors, bound.Name.Name); ref != nil {
			for len(tokens) > 0 && tokens[0].Offset < ref.StartOffset {
				tokens = tokens[1:]
			}
			return nil, nil, tokens, ctx.errorExpecting("a concrete overload selector independent of the constrained type parameter", tokens)
		}
	}
	var types *ast.FunctionParameterTypes
	if len(selectors) != 0 {
		types = ast.NewFunctionParameterTypes(selectors)
	}
	return types, bound, rest, nil
}

// Follow type positions only: labels, module qualifiers, and array sizes are
// not references to a type parameter. Array elements are named types or arrays.
func (ctx *parserContext) selectorBinderReference(node ast.Node, name string) *ast.Identifier {
	switch n := node.(type) {
	case *ast.Identifier:
		if n.Name == name {
			return n
		}
	case *ast.NilableType:
		return ctx.selectorBinderReference(n.InnerType, name)
	case *ast.FallibleType:
		return ctx.selectorBinderReference(n.InnerType, name)
	case *ast.GenericType:
		return selectorBinderReferenceIn(ctx, n.TypeArgs.Arguments, name)
	case *ast.TypeArgument:
		return ctx.selectorBinderReference(n.Type, name)
	case *ast.NamedTuple:
		return ctx.selectorBinderReference(n.TupleType, name)
	case *ast.ErrorTuple:
		return ctx.selectorBinderReference(n.TupleType, name)
	case *ast.TupleType:
		return selectorBinderReferenceIn(ctx, n.Members, name)
	case *ast.TupleTypeMember:
		return ctx.selectorBinderReference(n.Type, name)
	case *ast.LabeledTupleTypeMember:
		return ctx.selectorBinderReference(n.Type, name)
	case *ast.InlineUnion:
		return ctx.selectorBinderReference(n.UnionType, name)
	case *ast.UnionType:
		return selectorBinderReferenceIn(ctx, n.Members, name)
	case *ast.UnionWithError:
		return selectorBinderReferenceIn(ctx, n.Members, name)
	case *ast.UnionDeclaration:
		return selectorBinderReferenceIn(ctx, n.Members, name)
	case *ast.UnionDeclarationWithError:
		return selectorBinderReferenceIn(ctx, n.Members, name)
	case *ast.UnionMemberDeclaration:
		return ctx.selectorBinderReference(n.Member, name)
	case *ast.FunctionType:
		if ref := selectorBinderReferenceIn(ctx, n.Parameters, name); ref != nil {
			return ref
		}
		return ctx.selectorBinderReference(n.ReturnType.Type, name)
	case *ast.Parameter:
		return ctx.selectorBinderReference(n.Type, name)
	case *ast.LabeledParameter:
		return ctx.selectorBinderReference(n.Type, name)
	case *ast.RestParameter:
		return ctx.selectorBinderReference(n.Type, name)
	case *ast.LabeledRestParameter:
		return ctx.selectorBinderReference(n.RestType, name)
	case *ast.ContractDeclaration:
		return selectorBinderReferenceIn(ctx, n.Members.Members, name)
	case *ast.ContractField:
		if n.TypeParameter == nil || n.TypeParameter.Identifier.Name != name {
			return ctx.selectorBinderReference(n.Type, name)
		}
	case *ast.ContractFunction:
		if bound := n.LHS.BoundedTypeParameter; bound != nil && bound.Name.Name == name {
			return nil
		}
		if selectors := n.LHS.ParameterTypes; selectors != nil {
			for _, selector := range selectors.Parameters {
				if bare, ok := selector.(*ast.Identifier); ok && bare.Name == name {
					return nil // The nested declaration binds this name itself.
				}
			}
			if ref := selectorBinderReferenceIn(ctx, selectors.Parameters, name); ref != nil {
				return ref
			}
		}
		return ctx.selectorBinderReference(n.Type, name)
	}
	return nil
}

func selectorBinderReferenceIn[T ast.Node](ctx *parserContext, nodes []T, name string) *ast.Identifier {
	for _, node := range nodes {
		if ref := ctx.selectorBinderReference(node, name); ref != nil {
			return ref
		}
	}
	return nil
}

// bounded_type_parameter = lowercase_letter { letter | decimal_digit | "_" } ":" type_identifier .
func (ctx *parserContext) boundedTypeParameter(tokens []tok.Token) (*ast.BoundedTypeParameter, []tok.Token, error) {
	name, rest, err := ctx.Identifier(tokens)
	if err != nil {
		return nil, tokens, ErrNoMatch
	}
	var ok bool
	if rest, ok = Colon(rest); !ok {
		return nil, tokens, ErrNoMatch
	}
	if first, _ := utf8.DecodeRuneInString(name.Name); !unicode.IsLower(first) {
		// The colon commits this alternative; do not reinterpret it as a selector.
		return nil, tokens, ctx.errorExpecting("lowercase type parameter name", ctx.skipTrivia(tokens))
	}
	contract, rest, err := ctx.TypeIdentifier(rest)
	if err == ErrNoMatch {
		return nil, rest, ctx.errorExpecting("contract name", rest)
	}
	if err != nil {
		return nil, rest, err
	}
	return &ast.BoundedTypeParameter{Name: name, Contract: contract}, rest, nil
}

// function_declaration_type = ( "fn" "(" [ labeled_parameters | parameters ] ")" ( return_type | "_" ) )
//                           | ( "fx" "(" [ labeled_parameters | parameters ] ")" [ return_type | "_" ] ) .

func (ctx *parserContext) FunctionDeclarationType(tokens []tok.Token) (*ast.FunctionDeclarationType, []tok.Token, error) {
	remainder := ctx.skipTrivia(tokens)
	hasSideEffects := false
	switch ctx.peek(remainder).Type {
	case tok.TokKwFn:
		remainder = remainder[1:]
	case tok.TokKwFx:
		hasSideEffects = true
		remainder = remainder[1:]
	default:
		return nil, tokens, ErrNoMatch
	}

	var found bool
	if remainder, found = OpenParen(remainder); !found {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokOpenParen, remainder)
	}

	var parameters []ast.FunctionTypeParameter
	if remainder2, found := CloseParen(remainder); found {
		remainder = remainder2
	} else {
		if parameters, remainder, found = ctx.functionTypeParameters(remainder); !found {
			return nil, remainder, ctx.errorExpecting("function parameters", remainder)
		}

		if remainder, found = CloseParen(remainder); !found {
			return nil, remainder, ctx.errorExpectingTokenType(tok.TokCloseParen, remainder)
		}
	}

	if identifier, remainder2, err := ctx.Identifier(remainder); err == nil && identifier.Name == "_" {
		return ast.NewFunctionDeclarationType(hasSideEffects, parameters, nil, true), remainder2, nil
	}

	returnType, remainder, err := ctx.ReturnType(remainder)
	if err == nil {
		return ast.NewFunctionDeclarationType(hasSideEffects, parameters, returnType, false), remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if hasSideEffects {
		return ast.NewFunctionDeclarationType(true, parameters, nil, false), remainder, nil
	}

	return nil, remainder, ctx.errorExpecting("return type or _", remainder)
}

// block = "{" block_body "}" .

// block_body = { statement } expression .

func FunctionDeclaration(tokens []tok.Token) (*ast.FunctionDeclaration, []tok.Token, error) {
	return (&parserContext{}).FunctionDeclaration(tokens)
}

func FunctionDeclarationLHS(tokens []tok.Token) (*ast.FunctionDeclarationLHS, []tok.Token, error) {
	return (&parserContext{}).FunctionDeclarationLHS(tokens)
}

func declarationParameterTypes(tokens []tok.Token) (*ast.FunctionParameterTypes, *ast.BoundedTypeParameter, []tok.Token, error) {
	return (&parserContext{}).declarationParameterTypes(tokens)
}

func selectorBinderReference(node ast.Node, name string) *ast.Identifier {
	return (&parserContext{}).selectorBinderReference(node, name)
}

func boundedTypeParameter(tokens []tok.Token) (*ast.BoundedTypeParameter, []tok.Token, error) {
	return (&parserContext{}).boundedTypeParameter(tokens)
}

func FunctionDeclarationType(tokens []tok.Token) (*ast.FunctionDeclarationType, []tok.Token, error) {
	return (&parserContext{}).FunctionDeclarationType(tokens)
}
