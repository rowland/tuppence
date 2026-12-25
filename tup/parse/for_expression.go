package parse

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
)

// for_block = "{" { statement } [ expression ] "}" .

func (ctx *parserContext) ForBlock(tokens []tok.Token) (*ast.ForBlock, []tok.Token, error) {
	first := ctx.peek(ctx.skipComments(tokens))
	remainder, found := OpenBrace(tokens)
	if !found {
		return nil, tokens, ErrNoMatch
	}

	statements, remainder, err := ctx.nested().Statements(remainder)
	if err != nil && err != ErrNoMatch {
		return nil, remainder, err
	}

	var expression ast.Expression
	if len(statements) > 0 {
		if finalExpression, ok := statements[len(statements)-1].(ast.Expression); ok {
			expression = finalExpression
			statements = statements[:len(statements)-1]
		}
	}

	last := ctx.peek(ctx.skipComments(remainder))
	if remainder, found = CloseBrace(remainder); !found {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokCloseBrace, remainder)
	}

	block := ast.NewForBlock(statements, expression)
	block.SetPos(first.File, first.Offset, last.Offset+last.Length-first.Offset)
	return block, remainder, nil
}

// initializer = assignment .

func (ctx *parserContext) Initializer(tokens []tok.Token) (*ast.Initializer, []tok.Token, error) {
	assignment, remainder, err := ctx.Assignment(tokens)
	if err != nil {
		return nil, remainder, err
	}
	return ast.NewInitializer(assignment), remainder, nil
}

// iterable = expression .

func (ctx *parserContext) Iterable(tokens []tok.Token) (*ast.Iterable, []tok.Token, error) {
	expression, remainder, err := ctx.Expression(tokens)
	if err != nil {
		return nil, remainder, err
	}
	return ast.NewIterable(expression), remainder, nil
}

// step_expression = expression .

func (ctx *parserContext) StepExpression(tokens []tok.Token) (*ast.StepExpression, []tok.Token, error) {
	expression, remainder, err := ctx.Expression(tokens)
	if err != nil {
		return nil, remainder, err
	}
	return ast.NewStepExpression(expression), remainder, nil
}

// for_header = initializer [ ";" condition [ ";" step_expression ] ] .

func (ctx *parserContext) ForHeader(tokens []tok.Token) (*ast.ForHeader, []tok.Token, error) {
	ctx = ctx.header()
	initializer, remainder, err := ctx.Initializer(tokens)
	if err != nil {
		return nil, remainder, err
	}

	remainder2, found := ctx.skipComments(remainder), false
	if remainder2, found = SemiColon(remainder); !found {
		return ast.NewForHeader(initializer, nil, nil), remainder, nil
	}
	remainder = remainder2

	condition, remainder, err := ctx.Expression(remainder)
	if err == ErrNoMatch {
		return nil, remainder, ctx.errorExpecting("condition", remainder)
	} else if err != nil {
		return nil, remainder, err
	}

	if remainder2, found = SemiColon(remainder); !found {
		return ast.NewForHeader(initializer, condition, nil), remainder, nil
	}
	remainder = remainder2

	stepExpression, remainder, err := ctx.StepExpression(remainder)
	if err == ErrNoMatch {
		return nil, remainder, ctx.errorExpecting("step expression", remainder)
	} else if err != nil {
		return nil, remainder, err
	}

	return ast.NewForHeader(initializer, condition, stepExpression), remainder, nil
}

// iterable_header = assignment_lhs "in" iterable .

func (ctx *parserContext) IterableHeader(tokens []tok.Token) (*ast.IterableHeader, []tok.Token, error) {
	loopVar, remainder, err := ctx.AssignmentLHS(tokens)
	if err != nil {
		return nil, remainder, err
	}

	remainder = ctx.skipComments(remainder)
	if ctx.peek(remainder).Type != tok.TokKwIn {
		return nil, remainder, ErrNoMatch
	}
	remainder = remainder[1:]

	iterable, remainder, err := ctx.Iterable(remainder)
	if err != nil {
		return nil, remainder, err
	}

	return ast.NewIterableHeader(loopVar, iterable), remainder, nil
}

// for_in_header = ( initializer ";" assignment_lhs "in" iterable [ ";" step_expression ] )
//               | ( assignment_lhs "in" iterable ) .

func (ctx *parserContext) ForInHeader(tokens []tok.Token) (*ast.ForInHeader, []tok.Token, error) {
	ctx = ctx.header()
	if initializer, remainder, err := ctx.Initializer(tokens); err == nil {
		if remainder2, found := SemiColon(remainder); found {
			iterableHeader, remainder3, err := ctx.IterableHeader(remainder2)
			if err == nil {
				var stepExpression *ast.StepExpression
				if remainder4, found := SemiColon(remainder3); found {
					stepExpression, remainder3, err = ctx.StepExpression(remainder4)
					if err == ErrNoMatch {
						return nil, remainder3, ctx.errorExpecting("step expression", remainder3)
					} else if err != nil {
						return nil, remainder3, err
					}
				}

				return ast.NewForInHeader(initializer, iterableHeader.LoopVar, iterableHeader.Iterable, stepExpression), remainder3, nil
			} else if err != ErrNoMatch {
				return nil, remainder3, err
			}
		}
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	iterableHeader, remainder, err := ctx.IterableHeader(tokens)
	if err != nil {
		return nil, remainder, err
	}

	return ast.NewForInHeader(nil, iterableHeader.LoopVar, iterableHeader.Iterable, nil), remainder, nil
}

// for_expression = "for" [ for_header | for_in_header ] for_block .
func (ctx *parserContext) ForExpression(tokens []tok.Token) (*ast.ForExpression, []tok.Token, error) {
	remainder := ctx.skipTrivia(tokens)
	first := ctx.peek(remainder)
	if first.Type != tok.TokKwFor {
		return nil, tokens, ErrNoMatch
	}
	remainder = remainder[1:]

	if forBlock, remainder2, err := ctx.ForBlock(remainder); err == nil {
		return ast.NewForExpression(nil, forBlock), remainder2, nil
	} else if err != ErrNoMatch {
		return nil, remainder2, err
	}

	if header, remainder, err := ctx.ForInHeader(remainder); err == nil {
		forBlock, remainder, err := ctx.ForBlock(remainder)
		if err != nil {
			return nil, remainder, err
		}
		return ast.NewForExpression(header, forBlock), remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	header, remainder, err := ctx.ForHeader(remainder)
	if err != nil {
		return nil, remainder, err
	}

	forBlock, remainder, err := ctx.ForBlock(remainder)
	if err != nil {
		return nil, remainder, err
	}

	expr := ast.NewForExpression(header, forBlock)
	expr.SetPos(first.File, first.Offset, forBlock.StartOffset+forBlock.Length-first.Offset)
	return expr, remainder, nil
}

// inline_for_expression = "inline" "for" for_in_header for_block .

func (ctx *parserContext) InlineForExpression(tokens []tok.Token) (*ast.InlineForExpression, []tok.Token, error) {
	remainder := ctx.skipTrivia(tokens)
	if ctx.peek(remainder).Type != tok.TokKwInline {
		return nil, tokens, ErrNoMatch
	}
	remainder = remainder[1:]

	remainder = ctx.skipTrivia(remainder)
	if ctx.peek(remainder).Type != tok.TokKwFor {
		return nil, tokens, ErrNoMatch
	}
	remainder = remainder[1:]

	header, remainder, err := ctx.ForInHeader(remainder)
	if err != nil {
		return nil, remainder, err
	}

	forBlock, remainder, err := ctx.ForBlock(remainder)
	if err != nil {
		return nil, remainder, err
	}

	return ast.NewInlineForExpression(header, forBlock), remainder, nil
}

func ForBlock(tokens []tok.Token) (*ast.ForBlock, []tok.Token, error) {
	return (&parserContext{}).ForBlock(tokens)
}

func Initializer(tokens []tok.Token) (*ast.Initializer, []tok.Token, error) {
	return (&parserContext{}).Initializer(tokens)
}

func Iterable(tokens []tok.Token) (*ast.Iterable, []tok.Token, error) {
	return (&parserContext{}).Iterable(tokens)
}

func StepExpression(tokens []tok.Token) (*ast.StepExpression, []tok.Token, error) {
	return (&parserContext{}).StepExpression(tokens)
}

func ForHeader(tokens []tok.Token) (*ast.ForHeader, []tok.Token, error) {
	return (&parserContext{}).ForHeader(tokens)
}

func IterableHeader(tokens []tok.Token) (*ast.IterableHeader, []tok.Token, error) {
	return (&parserContext{}).IterableHeader(tokens)
}

func ForInHeader(tokens []tok.Token) (*ast.ForInHeader, []tok.Token, error) {
	return (&parserContext{}).ForInHeader(tokens)
}

// for_expression = "for" [ for_header | for_in_header ] for_block .
func ForExpression(tokens []tok.Token) (*ast.ForExpression, []tok.Token, error) {
	return (&parserContext{}).ForExpression(tokens)
}

func InlineForExpression(tokens []tok.Token) (*ast.InlineForExpression, []tok.Token, error) {
	return (&parserContext{}).InlineForExpression(tokens)
}
