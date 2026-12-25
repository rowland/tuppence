package parse

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
)

type expressionResult struct {
	expression ast.Expression
	remainder  []tok.Token
}

type rangeKey struct {
	first            *tok.Token
	length, capacity int
	controlHeader    bool
}

type parserContext struct {
	// Keys and remainders retain token backing arrays only until this parse returns.
	// Parser inputs and initialized parser globals are immutable during a parse.
	expressions   map[rangeKey]expressionResult
	controlHeader bool
}

// Copies share the memo table, but scope brace ownership to one grammar level.
// Operators and try stay at that level; delimited expressions start fresh.
func (ctx parserContext) header() *parserContext {
	ctx.controlHeader = true
	return &ctx
}

func (ctx parserContext) nested() *parserContext {
	ctx.controlHeader = false
	return &ctx
}
