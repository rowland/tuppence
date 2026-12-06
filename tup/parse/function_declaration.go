package parse

import (
	"unicode"
	"unicode/utf8"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/source"
	"github.com/rowland/tuppence/tup/tok"
)

// function_declaration = annotations function_declaration_lhs "=" function_declaration_type block .

func FunctionDeclaration(tokens []tok.Token) (*ast.FunctionDeclaration, []tok.Token, error) {
	annotations, remainder, err := Annotations(tokens)
	if err != nil {
		return nil, remainder, err
	}

	lhs, remainder, err := FunctionDeclarationLHS(remainder)
	if err != nil {
		return nil, remainder, err
	}

	var found bool
	if remainder, found = AssignOp(remainder); !found {
		return nil, tokens, ErrNoMatch
	}

	functionType, remainder, err := FunctionDeclarationType(remainder)
	if err != nil {
		return nil, remainder, err
	}

	body, remainder, err := Block(remainder)
	if err == ErrNoMatch {
		return nil, remainder, errorExpecting("function body", remainder)
	}
	if err != nil {
		return nil, remainder, err
	}

	declaration := ast.NewFunctionDeclaration(annotations.Annotations, lhs, functionType, body)
	first := skipTrivia(tokens)[0]
	last := tokens[len(tokens)-len(remainder)-1]
	declaration.SetPos(first.File, first.Offset, last.Offset+last.Length-first.Offset)
	return declaration, remainder, nil
}

// function_declaration_lhs = function_identifier [ bounded_type_parameter_list | function_parameter_types ] .

func FunctionDeclarationLHS(tokens []tok.Token) (*ast.FunctionDeclarationLHS, []tok.Token, error) {
	name, remainder, err := FunctionIdentifier(tokens)
	if err != nil {
		return nil, remainder, err
	}
	parameterTypes, bound, remainder, err := declarationParameterTypes(remainder)
	if err != nil && err != ErrNoMatch {
		return nil, remainder, err
	}

	lhs := ast.NewFunctionDeclarationLHS(name, parameterTypes)
	lhs.BoundedTypeParameter = bound
	return lhs, remainder, nil
}

// Keep the binder out of the positional selectors, wherever it was written.
func declarationParameterTypes(tokens []tok.Token) (*ast.FunctionParameterTypes, *ast.BoundedTypeParameter, []tok.Token, error) {
	rest, ok := OpenBracket(tokens)
	if !ok {
		return nil, nil, tokens, ErrNoMatch
	}
	var selectors []ast.FunctionParameterType
	var bound *ast.BoundedTypeParameter
	var bareBinderTokens []tok.Token
	for {
		entryTokens := rest
		entry, next, err := boundedTypeParameter(rest)
		switch err {
		case nil:
			if bound != nil {
				return nil, nil, entryTokens, errorExpecting("only one constrained type parameter", skipTrivia(entryTokens))
			}
			entry.SelectorOffset = len(selectors)
			bound, rest = entry, next
		case ErrNoMatch:
			selector, next, err := FunctionParameterType(rest)
			if err == ErrNoMatch && bound != nil {
				return nil, nil, rest, errorExpecting("overload selector", skipTrivia(rest))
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
				first := skipTrivia(rest)[0]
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
		return nil, nil, bareBinderTokens, errorExpecting("an overload selector alongside a constrained type parameter", skipTrivia(bareBinderTokens))
	}
	if rest, ok = CloseBracket(rest); !ok {
		return nil, nil, rest, errorExpectingTokenType(tok.TokCloseBracket, rest)
	}
	if bound != nil {
		if ref := selectorBinderReferenceIn(selectors, bound.Name.Name); ref != nil {
			for len(tokens) > 0 && tokens[0].Offset < ref.StartOffset {
				tokens = tokens[1:]
			}
			return nil, nil, tokens, errorExpecting("a concrete overload selector independent of the constrained type parameter", tokens)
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
func selectorBinderReference(node ast.Node, name string) *ast.Identifier {
	switch n := node.(type) {
	case *ast.Identifier:
		if n.Name == name {
			return n
		}
	case *ast.NilableType:
		return selectorBinderReference(n.InnerType, name)
	case *ast.FallibleType:
		return selectorBinderReference(n.InnerType, name)
	case *ast.GenericType:
		return selectorBinderReferenceIn(n.TypeArgs.Arguments, name)
	case *ast.TypeArgument:
		return selectorBinderReference(n.Type, name)
	case *ast.NamedTuple:
		return selectorBinderReference(n.TupleType, name)
	case *ast.ErrorTuple:
		return selectorBinderReference(n.TupleType, name)
	case *ast.TupleType:
		return selectorBinderReferenceIn(n.Members, name)
	case *ast.TupleTypeMember:
		return selectorBinderReference(n.Type, name)
	case *ast.LabeledTupleTypeMember:
		return selectorBinderReference(n.Type, name)
	case *ast.InlineUnion:
		return selectorBinderReference(n.UnionType, name)
	case *ast.UnionType:
		return selectorBinderReferenceIn(n.Members, name)
	case *ast.UnionWithError:
		return selectorBinderReferenceIn(n.Members, name)
	case *ast.UnionDeclaration:
		return selectorBinderReferenceIn(n.Members, name)
	case *ast.UnionDeclarationWithError:
		return selectorBinderReferenceIn(n.Members, name)
	case *ast.UnionMemberDeclaration:
		return selectorBinderReference(n.Member, name)
	case *ast.FunctionType:
		if ref := selectorBinderReferenceIn(n.Parameters, name); ref != nil {
			return ref
		}
		return selectorBinderReference(n.ReturnType.Type, name)
	case *ast.Parameter:
		return selectorBinderReference(n.Type, name)
	case *ast.LabeledParameter:
		return selectorBinderReference(n.Type, name)
	case *ast.RestParameter:
		return selectorBinderReference(n.Type, name)
	case *ast.LabeledRestParameter:
		return selectorBinderReference(n.RestType, name)
	case *ast.ContractDeclaration:
		return selectorBinderReferenceIn(n.Members.Members, name)
	case *ast.ContractField:
		if n.TypeParameter == nil || n.TypeParameter.Identifier.Name != name {
			return selectorBinderReference(n.Type, name)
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
			if ref := selectorBinderReferenceIn(selectors.Parameters, name); ref != nil {
				return ref
			}
		}
		return selectorBinderReference(n.Type, name)
	}
	return nil
}

func selectorBinderReferenceIn[T ast.Node](nodes []T, name string) *ast.Identifier {
	for _, node := range nodes {
		if ref := selectorBinderReference(node, name); ref != nil {
			return ref
		}
	}
	return nil
}

// bounded_type_parameter = lowercase_letter { letter | decimal_digit | "_" } ":" type_identifier .
func boundedTypeParameter(tokens []tok.Token) (*ast.BoundedTypeParameter, []tok.Token, error) {
	name, rest, err := Identifier(tokens)
	if err != nil {
		return nil, tokens, ErrNoMatch
	}
	var ok bool
	if rest, ok = Colon(rest); !ok {
		return nil, tokens, ErrNoMatch
	}
	if first, _ := utf8.DecodeRuneInString(name.Name); !unicode.IsLower(first) {
		// The colon commits this alternative; do not reinterpret it as a selector.
		return nil, tokens, errorExpecting("lowercase type parameter name", skipTrivia(tokens))
	}
	contract, rest, err := TypeIdentifier(rest)
	if err == ErrNoMatch {
		return nil, rest, errorExpecting("contract name", rest)
	}
	if err != nil {
		return nil, rest, err
	}
	return &ast.BoundedTypeParameter{Name: name, Contract: contract}, rest, nil
}

// function_declaration_type = ( "fn" "(" [ labeled_parameters | parameters ] ")" ( return_type | "_" ) )
//                           | ( "fx" "(" [ labeled_parameters | parameters ] ")" [ return_type | "_" ] ) .

func FunctionDeclarationType(tokens []tok.Token) (*ast.FunctionDeclarationType, []tok.Token, error) {
	remainder := skipTrivia(tokens)
	hasSideEffects := false
	switch peek(remainder).Type {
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
		return nil, remainder, errorExpectingTokenType(tok.TokOpenParen, remainder)
	}

	var parameters []ast.FunctionTypeParameter
	if remainder2, found := CloseParen(remainder); found {
		remainder = remainder2
	} else {
		if parameters, remainder, found = functionTypeParameters(remainder); !found {
			return nil, remainder, errorExpecting("function parameters", remainder)
		}

		if remainder, found = CloseParen(remainder); !found {
			return nil, remainder, errorExpectingTokenType(tok.TokCloseParen, remainder)
		}
	}

	if identifier, remainder2, err := Identifier(remainder); err == nil && identifier.Name == "_" {
		return ast.NewFunctionDeclarationType(hasSideEffects, parameters, nil, true), remainder2, nil
	}

	returnType, remainder, err := ReturnType(remainder)
	if err == nil {
		return ast.NewFunctionDeclarationType(hasSideEffects, parameters, returnType, false), remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if hasSideEffects {
		return ast.NewFunctionDeclarationType(true, parameters, nil, false), remainder, nil
	}

	return nil, remainder, errorExpecting("return type or _", remainder)
}

// block = "{" block_body "}" .

// block_body = { statement } expression .
