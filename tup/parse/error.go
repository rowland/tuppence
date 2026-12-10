package parse

import (
	"errors"
	"fmt"

	"github.com/rowland/tuppence/tup/source"
	"github.com/rowland/tuppence/tup/tok"
)

var ErrNoMatch = errors.New("no match")

type Error struct {
	Filename  string
	Expecting string
	Got       string
	Line      int
	Column    int
	// Fatal     bool
	SubErrors []error
	source    *source.Source
	offset    int32
}

func (err *Error) Error() string {
	loc := fmt.Sprintf("%d:%d", err.Line+1, err.Column+1)
	if err.Filename != "" {
		loc = fmt.Sprintf("--> %s:%d:%d", err.Filename, err.Line+1, err.Column+1)
	}
	msg := fmt.Sprintf("error: expecting %#v, got %#v", err.Expecting, err.Got)
	if len(err.SubErrors) > 0 {
		return fmt.Sprintf("%s: %v\n%s", msg, err.SubErrors, loc)
	}
	return fmt.Sprintf("%s\n%s", msg, loc)
}

func (ctx *parserContext) errorExpecting(expecting string, tokens []tok.Token) *Error {
	filename, got, line, column := ctx.errorGot(tokens)
	return ctx.errorWithSource(tokens, &Error{
		Filename:  filename,
		Expecting: expecting,
		Got:       got,
		Line:      line,
		Column:    column,
		// Fatal:     true,
		SubErrors: []error{},
	})
}

func (ctx *parserContext) errorExpectingOneOf(expecting string, tokens []tok.Token, errors []error) *Error {
	filename, got, line, column := ctx.errorGot(tokens)
	return ctx.errorWithSource(tokens, &Error{
		Filename:  filename,
		Expecting: expecting,
		Got:       got,
		Line:      line,
		Column:    column,
		// Fatal:     true,
		SubErrors: errors,
	})
}

func (ctx *parserContext) errorExpectingTokenType(tokenType tok.TokenType, tokens []tok.Token) *Error {
	filename, got, line, column := ctx.errorGot(tokens)
	return ctx.errorWithSource(tokens, &Error{
		Filename:  filename,
		Expecting: tok.TokenTypes[tokenType],
		Got:       got,
		Line:      line,
		Column:    column,
		// Fatal:     true,
		SubErrors: []error{},
	})
}

func (ctx *parserContext) errorNotExpecting(tokens []tok.Token) *Error {
	filename, got, line, column := ctx.errorGot(tokens)
	return ctx.errorWithSource(tokens, &Error{
		Filename:  filename,
		Expecting: "not " + got,
		Got:       got,
		Line:      line,
		Column:    column,
	})
}

func (ctx *parserContext) errorWithSource(tokens []tok.Token, err *Error) *Error {
	tokens = ctx.skipTrivia(tokens)
	if len(tokens) > 0 {
		err.source, err.offset = tokens[0].File, tokens[0].Offset
	}
	return err
}

func (ctx *parserContext) errorGot(tokens []tok.Token) (filename string, got string, line int, column int) {
	tokens = ctx.skipTrivia(tokens)
	if len(tokens) > 0 {
		if tokens[0].File != nil {
			filename = tokens[0].File.Filename
		}
		got = tokens[0].Value()
		line = tokens[0].Line()
		column = tokens[0].Column()
	}
	return filename, got, line, column
}

func errorExpecting(expecting string, tokens []tok.Token) *Error {
	return (&parserContext{}).errorExpecting(expecting, tokens)
}

func errorExpectingOneOf(expecting string, tokens []tok.Token, errors []error) *Error {
	return (&parserContext{}).errorExpectingOneOf(expecting, tokens, errors)
}

func errorExpectingTokenType(tokenType tok.TokenType, tokens []tok.Token) *Error {
	return (&parserContext{}).errorExpectingTokenType(tokenType, tokens)
}

func errorNotExpecting(tokens []tok.Token) *Error {
	return (&parserContext{}).errorNotExpecting(tokens)
}

func errorWithSource(tokens []tok.Token, err *Error) *Error {
	return (&parserContext{}).errorWithSource(tokens, err)
}

func errorGot(tokens []tok.Token) (filename string, got string, line int, column int) {
	return (&parserContext{}).errorGot(tokens)
}
