package parse

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
)

// scoped_identifier = identifier { "." identifier } | type_reference "." identifier .

func (ctx *parserContext) ScopedIdentifier(tokens []tok.Token) (*ast.ScopedIdentifier, []tok.Token, error) {
	if owner, rest, err := ctx.TypeReference(tokens); err == nil {
		return ctx.typeMemberName(owner, tokens, rest)
	} else if err != ErrNoMatch {
		return nil, rest, err
	}
	first, remainder, err := ctx.Identifier(tokens)
	if err != nil {
		return nil, remainder, err
	}

	identifiers := []*ast.Identifier{first}
	for {
		remainder2, found := Dot(remainder)
		if !found {
			break
		}

		next, remainder3, err := ctx.Identifier(remainder2)
		if err == ErrNoMatch {
			return nil, remainder2, ctx.errorExpecting("identifier", remainder2)
		} else if err != nil {
			return nil, remainder3, err
		}

		identifiers = append(identifiers, next)
		remainder = remainder3
	}

	name := ast.NewScopedIdentifier(identifiers)
	ctx.setTypeSpan(name, tokens, remainder)
	return name, remainder, nil
}

// constant = literal
//          | scoped_identifier .

func (ctx *parserContext) Constant(tokens []tok.Token) (*ast.Constant, []tok.Token, error) {
	if literal, remainder, err := ctx.Literal(tokens); err == nil {
		switch value := literal.(type) {
		case *ast.FloatLiteral:
			return ast.NewConstant(value), remainder, nil
		case *ast.IntegerLiteral:
			return ast.NewConstant(value), remainder, nil
		case *ast.BooleanLiteral:
			return ast.NewConstant(value), remainder, nil
		case *ast.StringLiteral:
			return ast.NewConstant(value), remainder, nil
		case *ast.InterpolatedStringLiteral:
			return ast.NewConstant(value), remainder, nil
		case *ast.RawStringLiteral:
			return ast.NewConstant(value), remainder, nil
		case *ast.MultiLineStringLiteral:
			return ast.NewConstant(value), remainder, nil
		case *ast.TupleLiteral:
			return ast.NewConstant(value), remainder, nil
		case *ast.ArrayLiteral:
			return ast.NewConstant(value), remainder, nil
		case *ast.SymbolLiteral:
			return ast.NewConstant(value), remainder, nil
		case *ast.RuneLiteral:
			return ast.NewConstant(value), remainder, nil
		default:
			return nil, remainder, ctx.errorExpecting("constant value", remainder)
		}
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if scopedIdentifier, remainder, err := ctx.ScopedIdentifier(tokens); err == nil {
		return ast.NewConstant(scopedIdentifier), remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	return nil, tokens, ErrNoMatch
}

func ScopedIdentifier(tokens []tok.Token) (*ast.ScopedIdentifier, []tok.Token, error) {
	return (&parserContext{}).ScopedIdentifier(tokens)
}

func Constant(tokens []tok.Token) (*ast.Constant, []tok.Token, error) {
	return (&parserContext{}).Constant(tokens)
}

// A bare name can still be a generic binder. Leave it as an Identifier
// for lexical resolution; only dotted value names are unambiguous here.
func (ctx *parserContext) scopedDefault(tokens []tok.Token) (*ast.ScopedIdentifier, []tok.Token, error) {
	name, r, err := ctx.ScopedIdentifier(tokens)
	if err == nil && len(name.Path) == 1 {
		return nil, tokens, ErrNoMatch
	}
	return name, r, err
}
func (ctx *parserContext) typeMemberName(owner *ast.TypeReference, tokens, rest []tok.Token) (*ast.ScopedIdentifier, []tok.Token, error) {
	after, ok := Dot(rest)
	if !ok {
		return nil, tokens, ErrNoMatch
	}
	member, tail, err := ctx.Identifier(after)
	if err != nil {
		return nil, after, ctx.errorExpecting("identifier", after)
	}
	name := ast.NewTypeMemberName(owner, member)
	ctx.setTypeSpan(name, tokens, tail)
	return name, tail, nil
}
