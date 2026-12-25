package parse

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
)

// literal = number
//         | boolean_literal
//         | string_literal
//         | interpolated_string_literal
//         | raw_string_literal
//         | multi_line_string_literal
//         | tuple_literal
//         | array_literal
//         | symbol_literal
//         | rune_literal .

func (ctx *parserContext) Literal(tokens []tok.Token) (item ast.Literal, remainder []tok.Token, err error) {
	// fmt.Println("Literal", tok.Types(tokens))
	remainder = ctx.skipTrivia(tokens)

	if number, remainder, err := ctx.Number(remainder); err == nil {
		return number, remainder, nil
	} else if err != ErrNoMatch {
		return nil, tokens, err
	}

	if booleanLiteral, remainder, err := ctx.BooleanLiteral(remainder); err == nil {
		return booleanLiteral, remainder, nil
	} else if err != ErrNoMatch {
		return nil, tokens, err
	}

	if stringLiteral, remainder, err := ctx.StringLiteral(remainder); err == nil {
		return stringLiteral, remainder, nil
	} else if err != ErrNoMatch {
		return nil, tokens, err
	}

	if interpolatedStringLiteral, remainder, err := ctx.InterpolatedStringLiteral(remainder); err == nil {
		return interpolatedStringLiteral, remainder, nil
	} else if err != ErrNoMatch {
		return nil, tokens, err
	}

	if rawStringLiteral, remainder, err := ctx.RawStringLiteral(remainder); err == nil {
		return rawStringLiteral, remainder, nil
	} else if err != ErrNoMatch {
		return nil, tokens, err
	}

	if multiLineStringLiteral, remainder, err := ctx.MultiLineStringLiteral(remainder); err == nil {
		return multiLineStringLiteral, remainder, nil
	} else if err != ErrNoMatch {
		return nil, tokens, err
	}

	tupleLiteral, remainder, err := ctx.nested().TupleLiteral(remainder)
	if err == nil {
		return tupleLiteral, remainder, nil
	} else if err != ErrNoMatch {
		return nil, tokens, err
	}

	arrayLiteral, remainder, err := ctx.ArrayLiteral(remainder)
	if err == nil {
		return arrayLiteral, remainder, nil
	} else if err != ErrNoMatch {
		return nil, tokens, err
	}

	symbolLiteral, remainder, err := ctx.SymbolLiteral(remainder)
	if err == nil {
		return symbolLiteral, remainder, nil
	} else if err != ErrNoMatch {
		return nil, tokens, err
	}

	if runeLiteral, remainder, err := ctx.RuneLiteral(remainder); err == nil {
		return runeLiteral, remainder, nil
	} else if err != ErrNoMatch {
		return nil, tokens, err
	}

	return nil, tokens, ErrNoMatch
}

// tuple_literal = empty_tuple | labeled_tuple_members | tuple_members .

func (ctx *parserContext) TupleLiteral(tokens []tok.Token) (tupleLiteral *ast.TupleLiteral, remainder []tok.Token, err error) {
	// fmt.Println("TupleLiteral", tok.Types(tokens))

	var members []*ast.TupleMember

	if tuple, rest, e := ctx.numericTupleLiteral(tokens); e != ErrNoMatch {
		return tuple, rest, e
	}

	if members, remainder, err = ctx.emptyTuple(tokens); err == nil {
		tuple := ast.NewTupleLiteral(false, members)
		first, last := ctx.skipTrivia(tokens)[0], tokens[len(tokens)-len(remainder)-1]
		tuple.SetPos(first.File, first.Offset, last.Offset+last.Length-first.Offset)
		return tuple, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if members, remainder, err = ctx.labeledTupleMembers(tokens); err == nil {
		tuple := ast.NewTupleLiteral(true, members)
		first, last := ctx.skipTrivia(tokens)[0], tokens[len(tokens)-len(remainder)-1]
		tuple.SetPos(first.File, first.Offset, last.Offset+last.Length-first.Offset)
		return tuple, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if members, remainder, err = ctx.tupleMembers(tokens); err == nil {
		tuple := ast.NewTupleLiteral(false, members)
		first, last := ctx.skipTrivia(tokens)[0], tokens[len(tokens)-len(remainder)-1]
		tuple.SetPos(first.File, first.Offset, last.Offset+last.Length-first.Offset)
		return tuple, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	return nil, tokens, ErrNoMatch
}

// empty_tuple = "(" ")" .

func (ctx *parserContext) emptyTuple(tokens []tok.Token) (tupleMembers []*ast.TupleMember, remainder []tok.Token, err error) {
	// fmt.Println("emptyTuple", tok.Types(tokens))

	var found bool
	if remainder, found = OpenParen(tokens); !found {
		return nil, tokens, ErrNoMatch
	}

	if remainder, found = CloseParen(remainder); found {
		return []*ast.TupleMember{}, remainder, nil
	}

	return nil, remainder, ErrNoMatch
}

// labeled_tuple_members = "(" labeled_tuple_member { "," labeled_tuple_member } [ "," ] ")" .

func (ctx *parserContext) labeledTupleMembers(tokens []tok.Token) (tupleMembers []*ast.TupleMember, remainder []tok.Token, err error) {
	// fmt.Println("labeledTupleMembers", tok.Types(tokens))

	var found bool
	if remainder, found = OpenParen(tokens); !found {
		return nil, tokens, ErrNoMatch
	}

	for {
		var member *ast.TupleMember
		if member, remainder, err = ctx.labeledTupleMember(remainder); err == nil {
			tupleMembers = append(tupleMembers, member)
		} else if err != ErrNoMatch {
			return nil, remainder, err
		}

		if remainder, found = Comma(remainder); !found {
			break
		}
	}

	remainder = ctx.skipTrivia(remainder)
	if remainder, found = CloseParen(remainder); !found && len(tupleMembers) > 0 {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokCloseParen, remainder)
	}

	if len(tupleMembers) > 0 {
		return tupleMembers, remainder, nil
	}

	return nil, remainder, ErrNoMatch
}

// labeled_tuple_member = identifier ":" tuple_member .

func (ctx *parserContext) labeledTupleMember(tokens []tok.Token) (labeledTupleMember *ast.TupleMember, remainder []tok.Token, err error) {
	// fmt.Println("labeledTupleMember", tok.Types(tokens))

	var identifier *ast.Identifier
	if identifier, remainder, err = ctx.Identifier(tokens); err != nil {
		return nil, remainder, err
	}

	var found bool
	if remainder, found = Colon(remainder); !found {
		return nil, tokens, ErrNoMatch
	}

	var expression ast.Expression
	if expression, remainder, err = ctx.Expression(remainder); err == nil {
		return ast.NewTupleMember(identifier, expression), remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	return nil, tokens, ErrNoMatch
}

// tuple_members = "(" tuple_member "," { tuple_member "," } [ tuple_member ] ")" .

func (ctx *parserContext) tupleMembers(tokens []tok.Token) (tupleMembers []*ast.TupleMember, remainder []tok.Token, err error) {
	// fmt.Println("tupleMembers", tok.Types(tokens))

	var found bool
	if remainder, found = OpenParen(tokens); !found {
		return nil, tokens, ErrNoMatch
	}

	hadComma := false
	for {
		var member *ast.TupleMember
		if member, remainder, err = ctx.tupleMember(remainder); err == nil {
			tupleMembers = append(tupleMembers, member)
		} else if err != ErrNoMatch {
			return nil, remainder, err
		} else {
			break
		}

		if remainder, found = Comma(remainder); !found {
			break
		}
		hadComma = true
	}
	if !hadComma {
		return nil, tokens, ErrNoMatch
	}

	remainder = ctx.skipTrivia(remainder)
	if remainder, found = CloseParen(remainder); !found && len(tupleMembers) > 0 {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokCloseParen, remainder)
	}

	if len(tupleMembers) > 0 {
		return tupleMembers, remainder, nil
	}

	return nil, remainder, ErrNoMatch
}

// tuple_member = expression .

func (ctx *parserContext) tupleMember(tokens []tok.Token) (tupleMember *ast.TupleMember, remainder []tok.Token, err error) {
	// fmt.Println("tupleMember", tok.Types(tokens))

	var expression ast.Expression
	if expression, remainder, err = ctx.Expression(tokens); err == nil {
		return ast.NewTupleMember(nil, expression), remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	return nil, remainder, ErrNoMatch
}

// symbol_literal = ":" identifier .

func (ctx *parserContext) SymbolLiteral(tokens []tok.Token) (symbolLiteral *ast.SymbolLiteral, remainder []tok.Token, err error) {
	remainder = ctx.skipTrivia(tokens)

	if ctx.peek(remainder).Type != tok.TokColonNoSpace {
		return nil, tokens, ErrNoMatch
	}

	var identifier *ast.Identifier
	if identifier, remainder, err = ctx.Identifier(remainder[1:]); err != nil {
		if err == ErrNoMatch {
			return nil, tokens, ErrNoMatch
		}
		return nil, remainder, err
	}

	return ast.NewSymbolLiteral(
		":"+identifier.String(),
		identifier.Source,
		identifier.StartOffset-1,
		identifier.Length+1,
	), remainder, nil
}

func Literal(tokens []tok.Token) (item ast.Literal, remainder []tok.Token, err error) {
	return (&parserContext{}).Literal(tokens)
}

func TupleLiteral(tokens []tok.Token) (tupleLiteral *ast.TupleLiteral, remainder []tok.Token, err error) {
	return (&parserContext{}).TupleLiteral(tokens)
}

func emptyTuple(tokens []tok.Token) (tupleMembers []*ast.TupleMember, remainder []tok.Token, err error) {
	return (&parserContext{}).emptyTuple(tokens)
}

func labeledTupleMembers(tokens []tok.Token) (tupleMembers []*ast.TupleMember, remainder []tok.Token, err error) {
	return (&parserContext{}).labeledTupleMembers(tokens)
}

func labeledTupleMember(tokens []tok.Token) (labeledTupleMember *ast.TupleMember, remainder []tok.Token, err error) {
	return (&parserContext{}).labeledTupleMember(tokens)
}

func tupleMembers(tokens []tok.Token) (tupleMembers []*ast.TupleMember, remainder []tok.Token, err error) {
	return (&parserContext{}).tupleMembers(tokens)
}

func tupleMember(tokens []tok.Token) (tupleMember *ast.TupleMember, remainder []tok.Token, err error) {
	return (&parserContext{}).tupleMember(tokens)
}

func SymbolLiteral(tokens []tok.Token) (symbolLiteral *ast.SymbolLiteral, remainder []tok.Token, err error) {
	return (&parserContext{}).SymbolLiteral(tokens)
}
