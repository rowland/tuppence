package parse

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
)

// string_literal = '"' { escape_sequence | byte_escape_sequence | unicode_escape_sequence | character - '"' - eol } '"' .

func (ctx *parserContext) StringLiteral(tokens []tok.Token) (lit *ast.StringLiteral, remainder []tok.Token, err error) {
	// fmt.Println("StringLiteral", tokens)
	remainder = ctx.skipTrivia(tokens)

	t := ctx.peek(remainder)
	if t.Type != tok.TokStrLit {
		return nil, tokens, ErrNoMatch
	} else if t.Invalid {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokStrLit, remainder)
	}

	value := t.Value()

	var sb strings.Builder
	for i := 1; i < len(value)-1; {
		if value[i] == '\\' {
			if bytes, length, matched := ctx.EscapeSequence(value[i:]); matched {
				sb.Write(bytes)
				i += length
			} else if bytes, length, matched, err := ctx.ByteEscapeSequence(value[i:]); matched {
				if err != nil {
					return nil, nil, err
				}
				sb.Write(bytes)
				i += length
			} else if bytes, length, matched, err := ctx.UnicodeEscapeSequence(value[i:]); matched {
				if err != nil {
					return nil, nil, err
				}
				sb.Write(bytes)
				i += length
			} else {
				return nil, nil, fmt.Errorf("invalid escape sequence: %s", value[i:])
			}
		} else {
			sb.WriteByte(value[i])
			i++
		}
	}
	stringValue := sb.String()
	return ast.NewStringLiteral(value, stringValue, t.File, t.Offset, t.Length), remainder[1:], nil
}

// escape_sequence = ( "\\n" | "\\t" | "\\\"" | "\\'" | "\\\\" | "\\r" | "\\b" | "\\f" | "\\v" | "\\0" | "\\`" ) .

func (ctx *parserContext) EscapeSequence(value string) (bytes []byte, length int, matched bool) {
	if len(value) < 2 || value[0] != '\\' {
		return nil, 0, false
	}
	switch value[1] {
	case 'n':
		return []byte{'\n'}, 2, true
	case 't':
		return []byte{'\t'}, 2, true
	case '"':
		return []byte{'"'}, 2, true
	case '\'':
		return []byte{'\''}, 2, true
	case '\\':
		return []byte{'\\'}, 2, true
	case 'r':
		return []byte{'\r'}, 2, true
	case 'b':
		return []byte{'\b'}, 2, true
	case 'f':
		return []byte{'\f'}, 2, true
	case 'v':
		return []byte{'\v'}, 2, true
	case '0':
		return []byte{0}, 2, true
	case '`':
		return []byte{'`'}, 2, true
	default:
		return nil, 0, false
	}
}

// byte_escape_sequence = "\\" "x" hex_digit hex_digit .

func (ctx *parserContext) ByteEscapeSequence(value string) (bytes []byte, length int, matched bool, err error) {
	if len(value) >= 4 && value[0] == '\\' && value[1] == 'x' {
		b, err := strconv.ParseUint(value[2:4], 16, 8)
		if err != nil {
			return nil, 0, true, err
		}
		return []byte{byte(b)}, 4, true, nil
	}
	return nil, 0, false, nil
}

// unicode_escape_sequence = "\\" "u" hex_digit hex_digit hex_digit hex_digit
//                         | "\\" "U" hex_digit hex_digit hex_digit hex_digit hex_digit hex_digit hex_digit hex_digit .

func (ctx *parserContext) UnicodeEscapeSequence(value string) (bytes []byte, length int, matched bool, err error) {
	if bytes, length, matched, err := ctx.Unicode16BitEscapeSequence(value); matched {
		return bytes, length, matched, err
	} else if bytes, length, matched, err := ctx.Unicode32BitEscapeSequence(value); matched {
		return bytes, length, matched, err
	}
	return nil, 0, false, nil
}

// "\\" "u" hex_digit hex_digit hex_digit hex_digit

func (ctx *parserContext) Unicode16BitEscapeSequence(value string) (bytes []byte, length int, matched bool, err error) {
	const sequenceLength = 6
	if len(value) >= sequenceLength && value[0] == '\\' && value[1] == 'u' {
		codepoint, err := strconv.ParseUint(value[2:sequenceLength], 16, 32)
		if err != nil {
			return nil, 0, true, err
		}
		r := rune(codepoint)
		if !utf8.ValidRune(r) {
			return nil, 0, true, fmt.Errorf("invalid Unicode escape sequence: %s", value[2:sequenceLength])
		}
		var buf [utf8.UTFMax]byte
		n := utf8.EncodeRune(buf[:], r)
		return buf[:n], sequenceLength, true, nil
	}
	return nil, 0, false, nil
}

// "\\" "U" hex_digit hex_digit hex_digit hex_digit hex_digit hex_digit hex_digit hex_digit

func (ctx *parserContext) Unicode32BitEscapeSequence(value string) (bytes []byte, length int, matched bool, err error) {
	const sequenceLength = 10
	if len(value) >= sequenceLength && value[0] == '\\' && value[1] == 'U' {
		codepoint, err := strconv.ParseUint(value[2:sequenceLength], 16, 32)
		if err != nil {
			return nil, 0, true, err
		}
		r := rune(codepoint)
		if !utf8.ValidRune(r) {
			return nil, 0, true, fmt.Errorf("invalid Unicode escape sequence: %s", value[2:sequenceLength])
		}
		var buf [utf8.UTFMax]byte
		n := utf8.EncodeRune(buf[:], r)
		return buf[:n], sequenceLength, true, nil
	}
	return nil, 0, false, nil
}

func StringLiteral(tokens []tok.Token) (lit *ast.StringLiteral, remainder []tok.Token, err error) {
	return (&parserContext{}).StringLiteral(tokens)
}

func EscapeSequence(value string) (bytes []byte, length int, matched bool) {
	return (&parserContext{}).EscapeSequence(value)
}

func ByteEscapeSequence(value string) (bytes []byte, length int, matched bool, err error) {
	return (&parserContext{}).ByteEscapeSequence(value)
}

func UnicodeEscapeSequence(value string) (bytes []byte, length int, matched bool, err error) {
	return (&parserContext{}).UnicodeEscapeSequence(value)
}

func Unicode16BitEscapeSequence(value string) (bytes []byte, length int, matched bool, err error) {
	return (&parserContext{}).Unicode16BitEscapeSequence(value)
}

func Unicode32BitEscapeSequence(value string) (bytes []byte, length int, matched bool, err error) {
	return (&parserContext{}).Unicode32BitEscapeSequence(value)
}
