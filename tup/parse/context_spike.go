package parse

import "github.com/rowland/tuppence/tup/tok"

const rangeNegativeLimit = 1024

type rangeKey struct {
	first            *tok.Token
	length, capacity int
}

type parserContext struct {
	// Keys and remainders retain token backing arrays only until this parse returns.
	// Parser inputs and initialized parser globals are immutable during a parse.
	rangeNegative map[rangeKey][]tok.Token
}
