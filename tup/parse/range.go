package parse

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
)

// range_bound = postfix_expression .

func (ctx *parserContext) RangeBound(tokens []tok.Token) (*ast.RangeBound, []tok.Token, error) {
	expr, remainder, err := ctx.postfixExpression(tokens, ctx.postfixBaseExpressionWithoutRange, false)
	if err != nil {
		return nil, remainder, err
	}

	return ast.NewRangeBound(expr), remainder, nil
}

// range = range_bound ".." range_bound .

func (ctx *parserContext) Range(tokens []tok.Token) (*ast.Range, []tok.Token, error) {
	if len(tokens) == 0 {
		return ctx.rangeUncached(tokens)
	}
	key := rangeKey{&tokens[0], len(tokens), cap(tokens)}
	if remainder, ok := ctx.rangeNegative[key]; ok {
		return nil, remainder, ErrNoMatch
	}
	node, remainder, err := ctx.rangeUncached(tokens)
	if err == ErrNoMatch && node == nil && len(ctx.rangeNegative) < rangeNegativeLimit {
		if ctx.rangeNegative == nil {
			ctx.rangeNegative = make(map[rangeKey][]tok.Token)
		}
		ctx.rangeNegative[key] = remainder
	}
	return node, remainder, err
}

func (ctx *parserContext) rangeUncached(tokens []tok.Token) (*ast.Range, []tok.Token, error) {
	start, remainder, err := ctx.RangeBound(tokens)
	if err != nil {
		return nil, remainder, err
	}

	remainder = ctx.skipTrivia(remainder)
	if ctx.peek(remainder).Type != tok.TokOpRange {
		return nil, tokens, ErrNoMatch
	}
	remainder = remainder[1:]

	end, remainder, err := ctx.RangeBound(remainder)
	if err == ErrNoMatch {
		return nil, remainder, ctx.errorExpecting("range bound", remainder)
	} else if err != nil {
		return nil, remainder, err
	}

	return ast.NewRange(start, end), remainder, nil
}

func RangeBound(tokens []tok.Token) (*ast.RangeBound, []tok.Token, error) {
	return (&parserContext{}).RangeBound(tokens)
}

func Range(tokens []tok.Token) (*ast.Range, []tok.Token, error) {
	return (&parserContext{}).Range(tokens)
}
