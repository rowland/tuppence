package parse

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
)

// block = "{" block_body "}" .

func (ctx *parserContext) Block(tokens []tok.Token) (expr *ast.Block, remainder []tok.Token, err error) {
	// fmt.Println("Block", tok.Types(tokens))
	var found bool
	if remainder, found = OpenBrace(tokens); !found {
		return nil, tokens, ErrNoMatch
	}

	var body *ast.BlockBody
	if body, remainder, err = ctx.BlockBody(remainder); err != nil {
		return nil, remainder, err
	}

	if remainder, found = CloseBrace(remainder); !found {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokCloseBrace, remainder)
	}

	block := ast.NewBlock(body)
	first := ctx.skipTrivia(tokens)[0]
	last := tokens[len(tokens)-len(remainder)-1]
	block.SetPos(first.File, first.Offset, last.Offset+last.Length-first.Offset)
	return block, remainder, nil
}

// block_body = { statement } expression .

func (ctx *parserContext) BlockBody(tokens []tok.Token) (expr *ast.BlockBody, remainder []tok.Token, err error) {
	// fmt.Println("BlockBody", tok.Types(tokens))
	var statements []ast.Statement
	if statements, remainder, err = ctx.nested().Statements(tokens); err != nil && err != ErrNoMatch {
		return nil, remainder, err
	}

	if len(statements) == 0 {
		return nil, remainder, ctx.errorExpecting("expression", remainder)
	}

	expression, ok := statements[len(statements)-1].(ast.Expression)
	if !ok {
		return nil, remainder, ctx.errorExpecting("expression", remainder)
	}

	return ast.NewBlockBody(statements[:len(statements)-1], expression), remainder, nil
}

func Block(tokens []tok.Token) (expr *ast.Block, remainder []tok.Token, err error) {
	return (&parserContext{}).Block(tokens)
}

func BlockBody(tokens []tok.Token) (expr *ast.BlockBody, remainder []tok.Token, err error) {
	return (&parserContext{}).BlockBody(tokens)
}
