package parse

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
)

// condition = expression .

func (ctx *parserContext) Condition(tokens []tok.Token) (ast.Expression, []tok.Token, error) {
	return ctx.header().Expression(tokens)
}

// else_block = "else" block .

func (ctx *parserContext) ElseBlock(tokens []tok.Token) (*ast.ElseBlock, []tok.Token, error) {
	remainder := ctx.skipTrivia(tokens)
	if ctx.peek(remainder).Type != tok.TokKwElse {
		return nil, tokens, ErrNoMatch
	}
	remainder = remainder[1:]

	block, remainder, err := ctx.Block(remainder)
	if err == ErrNoMatch {
		return nil, remainder, ctx.errorExpecting("block", remainder)
	} else if err != nil {
		return nil, remainder, err
	}

	return ast.NewElseBlock(block), remainder, nil
}

// if_expression = "if" condition block { "else" "if" condition block } [ else_block ] .

func (ctx *parserContext) IfExpression(tokens []tok.Token) (*ast.IfExpression, []tok.Token, error) {
	remainder := ctx.skipTrivia(tokens)
	if ctx.peek(remainder).Type != tok.TokKwIf {
		return nil, tokens, ErrNoMatch
	}
	remainder = remainder[1:]

	condition, remainder, err := ctx.Condition(remainder)
	if err == ErrNoMatch {
		return nil, remainder, ctx.errorExpecting("expression", remainder)
	} else if err != nil {
		return nil, remainder, err
	}

	block, remainder, err := ctx.Block(remainder)
	if err == ErrNoMatch {
		return nil, remainder, ctx.errorExpecting("block", remainder)
	} else if err != nil {
		return nil, remainder, err
	}

	conditions := []ast.Node{condition}
	blocks := []*ast.Block{block}
	hasElse := false

	for {
		remainder2 := ctx.skipTrivia(remainder)
		if ctx.peek(remainder2).Type != tok.TokKwElse {
			break
		}
		remainder2 = remainder2[1:]

		if ctx.peek(ctx.skipTrivia(remainder2)).Type != tok.TokKwIf {
			elseBlock, remainder3, err := ctx.ElseBlock(remainder)
			if err != nil {
				return nil, remainder3, err
			}
			blocks = append(blocks, elseBlock.Block)
			remainder = remainder3
			hasElse = true
			break
		}

		remainder2 = ctx.skipTrivia(remainder2)
		remainder2 = remainder2[1:]

		elseIfCondition, remainder3, err := ctx.Condition(remainder2)
		if err == ErrNoMatch {
			return nil, remainder3, ctx.errorExpecting("expression", remainder3)
		} else if err != nil {
			return nil, remainder3, err
		}

		elseIfBlock, remainder3, err := ctx.Block(remainder3)
		if err == ErrNoMatch {
			return nil, remainder3, ctx.errorExpecting("block", remainder3)
		} else if err != nil {
			return nil, remainder3, err
		}

		conditions = append(conditions, elseIfCondition)
		blocks = append(blocks, elseIfBlock)
		remainder = remainder3
	}

	expr := ast.NewIfExpression(conditions, blocks, hasElse)
	first := ctx.skipTrivia(tokens)[0]
	last := tokens[len(tokens)-len(remainder)-1]
	expr.SetPos(first.File, first.Offset, last.Offset+last.Length-first.Offset)
	return expr, remainder, nil
}

func Condition(tokens []tok.Token) (ast.Expression, []tok.Token, error) {
	return (&parserContext{}).Condition(tokens)
}

func ElseBlock(tokens []tok.Token) (*ast.ElseBlock, []tok.Token, error) {
	return (&parserContext{}).ElseBlock(tokens)
}

func IfExpression(tokens []tok.Token) (*ast.IfExpression, []tok.Token, error) {
	return (&parserContext{}).IfExpression(tokens)
}
