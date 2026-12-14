package parse

import (
	"strconv"
	"strings"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
)

// annotations = [ annotation { annotation } ] .

func (ctx *parserContext) Annotations(tokens []tok.Token) (annots *ast.Annotations, remainder []tok.Token, err error) {
	remainder = tokens
	var annotations []ast.Annotation
	for {
		var annotation ast.Annotation
		if annotation, remainder, err = ctx.Annotation(remainder); err == ErrNoMatch {
			break
		} else if err != nil {
			return nil, remainder, err
		}
		annotations = append(annotations, annotation)
	}

	return ast.NewAnnotations(annotations), remainder, nil
}

// annotation = namespaced_annotation | simple_annotation .

func (ctx *parserContext) Annotation(tokens []tok.Token) (annot ast.Annotation, remainder []tok.Token, err error) {
	var namespacedAnnotation *ast.NamespacedAnnotation
	if namespacedAnnotation, remainder, err = ctx.NamespacedAnnotation(tokens); err == nil {
		return namespacedAnnotation, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	var simpleAnnotation *ast.SimpleAnnotation
	if simpleAnnotation, remainder, err = ctx.SimpleAnnotation(tokens); err == nil {
		return simpleAnnotation, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	return nil, tokens, ErrNoMatch
}

// namespaced_annotation = "@" namespace ":" identifier annotation_value eol .

func (ctx *parserContext) NamespacedAnnotation(tokens []tok.Token) (annot *ast.NamespacedAnnotation, remainder []tok.Token, err error) {
	var found bool
	if remainder, found = At(tokens); !found {
		return nil, tokens, ErrNoMatch
	}

	var namespace string
	if namespace, remainder, err = ctx.Namespace(remainder); err == ErrNoMatch {
		return nil, tokens, ErrNoMatch
	} else if err != nil {
		return nil, remainder, err
	}

	if remainder, found = Colon(remainder); !found {
		return nil, tokens, ErrNoMatch
	}

	var identifier *ast.Identifier
	if identifier, remainder, err = ctx.Identifier(remainder); err == ErrNoMatch {
		return nil, tokens, ctx.errorExpecting("identifier", remainder)
	} else if err != nil {
		return nil, remainder, err
	}

	var annotationValue ast.AnnotationValue
	if annotationValue, remainder, err = ctx.AnnotationValue(remainder); err != nil {
		return nil, remainder, ctx.errorExpecting("annotation_value", remainder)
	}

	if remainder, found = EOL(remainder); !found {
		return nil, remainder, ErrNoMatch
	}

	return ast.NewNamespacedAnnotation(namespace, identifier.Name, annotationValue), remainder, nil
}

// simple_annotation = "@" (identifier | boolean_literal) eol .

func (ctx *parserContext) SimpleAnnotation(tokens []tok.Token) (annot *ast.SimpleAnnotation, remainder []tok.Token, err error) {
	var found bool
	if remainder, found = At(tokens); !found {
		return nil, tokens, ErrNoMatch
	}

	// @true and @false are keywords here, not assignable identifiers.
	if ctx.peek(remainder).Type == tok.TokBoolLit {
		literal, rest, err := ctx.BooleanLiteral(remainder)
		if err != nil {
			return nil, rest, err
		}
		if rest, found = EOL(rest); !found {
			return nil, tokens, ErrNoMatch
		}
		return ast.NewSimpleAnnotation(literal.Value), rest, nil
	}
	var identifier *ast.Identifier
	if identifier, remainder, err = ctx.Identifier(remainder); err == ErrNoMatch {
		return nil, tokens, ErrNoMatch
	} else if err != nil {
		return nil, remainder, err
	}

	if remainder, found = EOL(remainder); !found {
		return nil, remainder, ErrNoMatch
	}

	return ast.NewSimpleAnnotation(identifier.Name), remainder, nil
}

// namespace = letter { letter | decimal_digit | "_" } .

func (ctx *parserContext) Namespace(tokens []tok.Token) (namespace string, remainder []tok.Token, err error) {
	// The core @type: namespace is a keyword outside annotations.
	if ctx.peek(tokens).Type == tok.TokKwType {
		return "type", tokens[1:], nil
	}
	// identifier = ( lowercase_letter | "_" ) { letter | decimal_digit | "_" } .
	var identifier *ast.Identifier
	if identifier, remainder, err = ctx.Identifier(tokens); err == ErrNoMatch {
		return "", tokens, ErrNoMatch
	} else if err != nil {
		return "", remainder, err
	}
	if strings.HasPrefix(identifier.Name, "_") {
		return "", tokens, ErrNoMatch
	}
	return identifier.Name, remainder, nil
}

// annotation_value = string_literal | ["-"] number | boolean_literal | type_reference .

func (ctx *parserContext) AnnotationValue(tokens []tok.Token) (value ast.AnnotationValue, remainder []tok.Token, err error) {
	var stringLiteral *ast.StringLiteral
	if stringLiteral, remainder, err = ctx.StringLiteral(tokens); err == nil {
		return stringLiteral, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	// In metadata the sign is part of the value, not a unary expression.
	numeric := ctx.skipTrivia(tokens)
	sign := ctx.peek(numeric)
	negative := sign.Type == tok.TokOpMinus
	if negative {
		numeric = numeric[1:]
		if ctx.peek(numeric).Type == tok.TokEOL {
			return nil, tokens, ErrNoMatch
		}
	}
	var integerLiteral *ast.IntegerLiteral
	if integerLiteral, remainder, err = ctx.IntegerLiteral(numeric); err == nil {
		if negative {
			// Parse with the sign: the magnitude of MinInt64 alone overflows int64.
			base := 0 // Honor explicit 0b, 0o and 0x prefixes.
			if integerLiteral.Base == 10 {
				base = 10
			} // Leading zeros are decimal.
			n, parseErr := strconv.ParseInt("-"+strings.ReplaceAll(integerLiteral.Value, "_", ""), base, 64)
			integerLiteral.IntegerValue = n
			integerLiteral.Overflow = parseErr != nil
			integerLiteral.Value = "-" + integerLiteral.Value
			integerLiteral.Length += integerLiteral.StartOffset - sign.Offset
			integerLiteral.StartOffset = sign.Offset
		}
		return integerLiteral, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	var floatLiteral *ast.FloatLiteral
	if floatLiteral, remainder, err = ctx.FloatLiteral(numeric); err == nil {
		if negative {
			floatLiteral.Value = "-" + floatLiteral.Value
			floatLiteral.FloatValue = -floatLiteral.FloatValue
			floatLiteral.Length += floatLiteral.StartOffset - sign.Offset
			floatLiteral.StartOffset = sign.Offset
		}
		return floatLiteral, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if negative {
		return nil, tokens, ErrNoMatch
	}
	var booleanLiteral *ast.BooleanLiteral
	if booleanLiteral, remainder, err = ctx.BooleanLiteral(tokens); err == nil {
		return booleanLiteral, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	var typeReference *ast.TypeReference
	if typeReference, remainder, err = ctx.TypeReference(tokens); err == nil {
		return typeReference, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	return nil, tokens, ErrNoMatch
}

func Annotations(tokens []tok.Token) (annots *ast.Annotations, remainder []tok.Token, err error) {
	return (&parserContext{}).Annotations(tokens)
}

func Annotation(tokens []tok.Token) (annot ast.Annotation, remainder []tok.Token, err error) {
	return (&parserContext{}).Annotation(tokens)
}

func NamespacedAnnotation(tokens []tok.Token) (annot *ast.NamespacedAnnotation, remainder []tok.Token, err error) {
	return (&parserContext{}).NamespacedAnnotation(tokens)
}

func SimpleAnnotation(tokens []tok.Token) (annot *ast.SimpleAnnotation, remainder []tok.Token, err error) {
	return (&parserContext{}).SimpleAnnotation(tokens)
}

func Namespace(tokens []tok.Token) (namespace string, remainder []tok.Token, err error) {
	return (&parserContext{}).Namespace(tokens)
}

func AnnotationValue(tokens []tok.Token) (value ast.AnnotationValue, remainder []tok.Token, err error) {
	return (&parserContext{}).AnnotationValue(tokens)
}
