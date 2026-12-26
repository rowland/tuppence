package parse

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
)

// function_type = ( "fn" | "fx" ) "(" [ labeled_parameters | parameters ] ")" return_type .

func (ctx *parserContext) FunctionType(tokens []tok.Token) (*ast.FunctionType, []tok.Token, error) {
	return ctx.functionType(tokens, ctx.functionTypeParameterValue)
}

// Only the immediate parameter values of a contract operation differ. Nested
// function types always re-enter through FunctionType with ordinary syntax.
type parameterValueParser func([]tok.Token) (ast.FunctionTypeParameterType, []tok.Token, error)

func (ctx *parserContext) functionType(tokens []tok.Token, value parameterValueParser) (*ast.FunctionType, []tok.Token, error) {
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
		if parameters, remainder, found = ctx.signatureParameters(remainder, value); !found {
			return nil, remainder, ctx.errorExpecting("function parameters", remainder)
		}

		if remainder, found = CloseParen(remainder); !found {
			return nil, remainder, ctx.errorExpectingTokenType(tok.TokCloseParen, remainder)
		}
	}

	returnType, remainder, err := ctx.ReturnType(remainder)
	if err == ErrNoMatch {
		return nil, remainder, ctx.errorExpecting("return type", remainder)
	} else if err != nil {
		return nil, remainder, err
	}

	return ast.NewFunctionType(hasSideEffects, parameters, returnType), remainder, nil
}

func (ctx *parserContext) functionTypeParameters(tokens []tok.Token) ([]ast.FunctionTypeParameter, []tok.Token, bool) {
	return ctx.signatureParameters(tokens, ctx.functionTypeParameterValue)
}

func (ctx *parserContext) signatureParameters(tokens []tok.Token, value parameterValueParser) ([]ast.FunctionTypeParameter, []tok.Token, bool) {
	if parameters, remainder, err := parameterList(tokens, ctx.labeledFunctionTypeParameter, value); err == nil {
		return parameters, remainder, true
	}

	if parameters, remainder, err := parameterList(tokens, ctx.positionalFunctionTypeParameter, value); err == nil {
		return parameters, remainder, true
	}

	return nil, tokens, false
}

// labeled_parameters = ( labeled_parameter | labeled_rest_parameter ) { "," ( labeled_parameter | labeled_rest_parameter ) } [ "," ] .

func (ctx *parserContext) LabeledParameters(tokens []tok.Token) ([]ast.FunctionTypeParameter, []tok.Token, error) {
	return parameterList(tokens, ctx.labeledFunctionTypeParameter, ctx.functionTypeParameterValue)
}

type formalParser func([]tok.Token, parameterValueParser) (ast.FunctionTypeParameter, []tok.Token, error)

func parameterList(tokens []tok.Token, parse formalParser, value parameterValueParser) ([]ast.FunctionTypeParameter, []tok.Token, error) {
	first, remainder, err := parse(tokens, value)
	if err != nil {
		return nil, remainder, err
	}

	parameters := []ast.FunctionTypeParameter{first}
	for {
		remainder2, found := Comma(remainder)
		if !found {
			break
		}

		next, remainder3, err := parse(remainder2, value)
		if err == ErrNoMatch {
			return parameters, remainder2, nil
		} else if err != nil {
			return nil, remainder3, err
		}

		parameters = append(parameters, next)
		remainder = remainder3
	}

	return parameters, remainder, nil
}

func (ctx *parserContext) labeledFunctionTypeParameter(tokens []tok.Token, value parameterValueParser) (ast.FunctionTypeParameter, []tok.Token, error) {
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

	if _, _, err := ctx.RestOperator(remainder); err == nil {
		restParameter, remainder, err := ctx.RestParameter(remainder)
		if err != nil {
			return nil, remainder, err
		}
		return ast.NewLabeledRestParameter(annotations, identifier, restParameter), remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	paramType, remainder, err := value(remainder)
	if err == ErrNoMatch {
		return nil, remainder, ctx.errorExpecting("parameter type", remainder)
	} else if err != nil {
		return nil, remainder, err
	}

	return ast.NewLabeledParameter(annotations, identifier, paramType), remainder, nil
}

// parameters = ( parameter | rest_parameter ) { "," ( parameter | rest_parameter ) } [ "," ] .

func (ctx *parserContext) Parameters(tokens []tok.Token) ([]ast.FunctionTypeParameter, []tok.Token, error) {
	return parameterList(tokens, ctx.positionalFunctionTypeParameter, ctx.functionTypeParameterValue)
}

func (ctx *parserContext) positionalFunctionTypeParameter(tokens []tok.Token, value parameterValueParser) (ast.FunctionTypeParameter, []tok.Token, error) {
	if parameter, remainder, err := ctx.RestParameter(tokens); err == nil {
		return parameter, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if parameter, remainder, err := ctx.parameter(tokens, value); err == nil {
		return parameter, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	return nil, tokens, ErrNoMatch
}

// parameter = annotations ( nilable_type
//                         | type
//                         | constant
//                         | union_type
//                         | union_declaration ) .

func (ctx *parserContext) Parameter(tokens []tok.Token) (*ast.Parameter, []tok.Token, error) {
	return ctx.parameter(tokens, ctx.functionTypeParameterValue)
}

func (ctx *parserContext) parameter(tokens []tok.Token, value parameterValueParser) (*ast.Parameter, []tok.Token, error) {
	annotations, remainder, err := ctx.Annotations(tokens)
	if err != nil {
		return nil, remainder, err
	}

	paramType, remainder, err := value(remainder)
	if err != nil {
		return nil, remainder, err
	}

	return ast.NewParameter(annotations, paramType), remainder, nil
}

// labeled_parameter = annotations identifier ":" ( nilable_type
//                                              | type
//                                              | constant
//                                              | union_type
//                                              | union_declaration ) .

func (ctx *parserContext) LabeledParameter(tokens []tok.Token) (*ast.LabeledParameter, []tok.Token, error) {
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

	paramType, remainder, err := ctx.functionTypeParameterValue(remainder)
	if err == ErrNoMatch {
		return nil, remainder, ctx.errorExpecting("parameter type", remainder)
	} else if err != nil {
		return nil, remainder, err
	}

	return ast.NewLabeledParameter(annotations, identifier, paramType), remainder, nil
}

// rest_parameter = "..." type .

func (ctx *parserContext) RestParameter(tokens []tok.Token) (*ast.RestParameter, []tok.Token, error) {
	_, remainder, err := ctx.RestOperator(tokens)
	if err == ErrNoMatch {
		return nil, tokens, ErrNoMatch
	} else if err != nil {
		return nil, remainder, err
	}

	paramType, remainder, err := ctx.Type(remainder)
	if err == ErrNoMatch {
		return nil, remainder, ctx.errorExpecting("type", remainder)
	} else if err != nil {
		return nil, remainder, err
	}

	return ast.NewRestParameter(paramType), remainder, nil
}

// labeled_rest_parameter = annotations identifier ":" rest_parameter .

func (ctx *parserContext) LabeledRestParameter(tokens []tok.Token) (*ast.LabeledRestParameter, []tok.Token, error) {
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

	restParameter, remainder, err := ctx.RestParameter(remainder)
	if err == ErrNoMatch {
		return nil, remainder, ctx.errorExpecting("rest parameter", remainder)
	} else if err != nil {
		return nil, remainder, err
	}

	return ast.NewLabeledRestParameter(annotations, identifier, restParameter), remainder, nil
}

func (ctx *parserContext) functionTypeParameterValue(tokens []tok.Token) (ast.FunctionTypeParameterType, []tok.Token, error) {
	if name, r, e := ctx.scopedDefault(tokens); e == nil {
		return name, r, nil
	} else if e != ErrNoMatch {
		return nil, r, e
	}
	if nilableType, remainder, err := ctx.NilableType(tokens); err == nil {
		return nilableType, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if functionType, remainder, err := ctx.FunctionType(tokens); err == nil {
		return functionType, remainder, nil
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

	if errorTuple, remainder, err := ctx.ErrorTuple(tokens); err == nil {
		return errorTuple, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if genericType, remainder, err := ctx.GenericType(tokens); err == nil {
		return genericType, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	// A parenthesized union and a tuple type share "(". Try the union, then
	// the tuple, and keep a real tuple error ahead of the union's no-match.
	remainder := ctx.skipTrivia(tokens)
	if ctx.peek(remainder).Type == tok.TokOpenParen {
		inlineUnion, inlineRemainder, inlineErr := ctx.InlineUnion(tokens)
		if inlineErr == nil {
			return inlineUnion, inlineRemainder, nil
		}
		tupleType, tupleRemainder, tupleErr := ctx.TupleType(tokens)
		if tupleErr == nil {
			return tupleType, tupleRemainder, nil
		} else if tupleErr != ErrNoMatch {
			return nil, tupleRemainder, tupleErr
		}
		if inlineErr != ErrNoMatch {
			return nil, inlineRemainder, inlineErr
		}
	}

	if unionDeclaration, remainder, err := ctx.UnionDeclaration(tokens); err == nil {
		return unionDeclaration, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if unionType, remainder, err := ctx.UnionType(tokens); err == nil {
		return unionType, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if literal, remainder, err := ctx.Literal(tokens); err == nil {
		paramType, ok := literal.(ast.FunctionTypeParameterType)
		if !ok {
			return nil, remainder, ctx.errorExpecting("parameter type", remainder)
		}
		return paramType, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	// local_type_reference = type_reference | identifier .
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

	return nil, tokens, ErrNoMatch
}

// type = fixed_size_array
//      | dynamic_array
//      | function_type
//      | error_tuple
//      | generic_type
//      | inline_union
//      | tuple_type
//      | local_type_reference .

func (ctx *parserContext) Type(tokens []tok.Token) (ast.TypeNode, []tok.Token, error) {
	if functionType, remainder, err := ctx.FunctionType(tokens); err == nil {
		return functionType, remainder, nil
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

	if errorTuple, remainder, err := ctx.ErrorTuple(tokens); err == nil {
		return errorTuple, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if genericType, remainder, err := ctx.GenericType(tokens); err == nil {
		return genericType, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	remainder := ctx.skipTrivia(tokens)
	if ctx.peek(remainder).Type == tok.TokOpenParen {
		inlineUnion, inlineRemainder, inlineErr := ctx.InlineUnion(tokens)
		if inlineErr == nil {
			return inlineUnion, inlineRemainder, nil
		}

		tupleType, tupleRemainder, tupleErr := ctx.TupleType(tokens)
		if tupleErr == nil {
			return tupleType, tupleRemainder, nil
		} else if tupleErr != ErrNoMatch {
			return nil, tupleRemainder, tupleErr
		}

		if inlineErr != ErrNoMatch {
			return nil, inlineRemainder, inlineErr
		}
	}

	// local_type_reference = type_reference | identifier .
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

	return nil, tokens, ErrNoMatch
}

func FunctionType(tokens []tok.Token) (*ast.FunctionType, []tok.Token, error) {
	return (&parserContext{}).FunctionType(tokens)
}

func functionTypeParameters(tokens []tok.Token) ([]ast.FunctionTypeParameter, []tok.Token, bool) {
	return (&parserContext{}).functionTypeParameters(tokens)
}

func LabeledParameters(tokens []tok.Token) ([]ast.FunctionTypeParameter, []tok.Token, error) {
	return (&parserContext{}).LabeledParameters(tokens)
}

func labeledFunctionTypeParameter(tokens []tok.Token) (ast.FunctionTypeParameter, []tok.Token, error) {
	ctx := &parserContext{}
	return ctx.labeledFunctionTypeParameter(tokens, ctx.functionTypeParameterValue)
}

func Parameters(tokens []tok.Token) ([]ast.FunctionTypeParameter, []tok.Token, error) {
	return (&parserContext{}).Parameters(tokens)
}

func positionalFunctionTypeParameter(tokens []tok.Token) (ast.FunctionTypeParameter, []tok.Token, error) {
	ctx := &parserContext{}
	return ctx.positionalFunctionTypeParameter(tokens, ctx.functionTypeParameterValue)
}

func Parameter(tokens []tok.Token) (*ast.Parameter, []tok.Token, error) {
	return (&parserContext{}).Parameter(tokens)
}

func LabeledParameter(tokens []tok.Token) (*ast.LabeledParameter, []tok.Token, error) {
	return (&parserContext{}).LabeledParameter(tokens)
}

func RestParameter(tokens []tok.Token) (*ast.RestParameter, []tok.Token, error) {
	return (&parserContext{}).RestParameter(tokens)
}

func LabeledRestParameter(tokens []tok.Token) (*ast.LabeledRestParameter, []tok.Token, error) {
	return (&parserContext{}).LabeledRestParameter(tokens)
}

func functionTypeParameterValue(tokens []tok.Token) (ast.FunctionTypeParameterType, []tok.Token, error) {
	return (&parserContext{}).functionTypeParameterValue(tokens)
}

func Type(tokens []tok.Token) (ast.TypeNode, []tok.Token, error) {
	return (&parserContext{}).Type(tokens)
}
