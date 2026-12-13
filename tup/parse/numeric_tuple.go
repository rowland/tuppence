package parse

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
	"strconv"
	"strings"
)

// numericTupleLiteral tries the numeric form without claiming ordinary grouping.
func (ctx *parserContext) numericTupleLiteral(tokens []tok.Token) (*ast.TupleLiteral, []tok.Token, error) {
	rest, ok := OpenParen(tokens)
	if !ok {
		return nil, tokens, ErrNoMatch
	}
	// Avoid recursively parsing ordinary grouping twice. Look only at this
	// tuple's own delimiters; nested numeric tuples are handled by Expression.
	depth, hasNumeric := 0, false
	for i := 0; i < len(rest); i++ {
		switch rest[i].Type {
		case tok.TokOpenParen, tok.TokOpenBracket, tok.TokOpenBrace:
			depth++
		case tok.TokCloseParen, tok.TokCloseBracket, tok.TokCloseBrace:
			if depth == 0 {
				i = len(rest)
				continue
			}
			depth--
		case tok.TokDecLit:
			if depth == 0 {
				if _, found := Colon(rest[i+1:]); found {
					hasNumeric = true
				}
			}
		}
	}
	if !hasNumeric {
		return nil, tokens, ErrNoMatch
	}
	var members []*ast.TupleMember
	var memberStarts [][]tok.Token
	numeric := false
	var labeledAt []tok.Token
	for {
		start := ctx.skipTrivia(rest)
		label := ""
		var identifier *ast.Identifier
		if ctx.peek(start).Type == tok.TokDecLit && !ctx.peek(start).Invalid {
			if after, found := Colon(start[1:]); found {
				label = start[0].Value()
				rest = after
				numeric = true
			}
		}
		if label == "" {
			if id, after, err := ctx.Identifier(start); err == nil {
				if afterColon, found := Colon(after); found {
					identifier = id
					rest = afterColon
					if labeledAt == nil {
						labeledAt = start
					}
				}
			}
		}
		value, after, err := ctx.Expression(rest)
		if err != nil {
			if err != ErrNoMatch {
				return nil, after, err
			}
			if numeric {
				return nil, rest, ctx.errorExpecting("tuple member expression", rest)
			}
			return nil, tokens, ErrNoMatch
		}
		member := ast.NewTupleMember(identifier, value)
		member.NumericLabel = label
		if label != "" {
			member.SetPos(start[0].File, start[0].Offset, start[0].Length)
		}
		members = append(members, member)
		memberStarts = append(memberStarts, start)
		rest = after
		if afterComma, found := Comma(rest); found {
			rest = ctx.skipTrivia(afterComma)
			if afterClose, found := CloseParen(rest); found {
				rest = afterClose
				break
			}
			continue
		}
		if afterClose, found := CloseParen(rest); found {
			rest = afterClose
			break
		}
		if numeric {
			return nil, rest, ctx.errorExpectingTokenType(tok.TokCloseParen, rest)
		}
		return nil, tokens, ErrNoMatch
	}
	if !numeric {
		return nil, tokens, ErrNoMatch
	}
	if labeledAt != nil {
		return nil, labeledAt, ctx.errorExpecting("numeric tuple without identifier labels", labeledAt)
	}
	seen := make(map[string]bool, len(members))
	numericSeen := false
	for i, member := range members {
		slot := member.NumericLabel
		if slot == "" {
			if numericSeen {
				return nil, memberStarts[i], ctx.errorExpecting("numeric label after numeric tuple label", memberStarts[i])
			}
			slot = strconv.Itoa(i)
		} else {
			numericSeen = true
			slot = strings.TrimLeft(strings.ReplaceAll(slot, "_", ""), "0")
			if slot == "" {
				slot = "0"
			}
		}
		if seen[slot] {
			return nil, memberStarts[i], ctx.errorExpecting("unique tuple slots", memberStarts[i])
		}
		seen[slot] = true
	}
	for i := range members {
		if !seen[strconv.Itoa(i)] {
			for j, member := range members {
				if member.NumericLabel != "" {
					slot := strings.TrimLeft(strings.ReplaceAll(member.NumericLabel, "_", ""), "0")
					if slot == "" {
						slot = "0"
					}
					if len(slot) > len(strconv.Itoa(len(members)-1)) || (len(slot) == len(strconv.Itoa(len(members)-1)) && slot > strconv.Itoa(len(members)-1)) {
						return nil, memberStarts[j], ctx.errorExpecting("dense tuple slots", memberStarts[j])
					}
				}
			}
			return nil, memberStarts[0], ctx.errorExpecting("dense tuple slots", memberStarts[0])
		}
	}
	tuple := ast.NewTupleLiteral(true, members)
	first, last := ctx.skipTrivia(tokens)[0], tokens[len(tokens)-len(rest)-1]
	tuple.SetPos(first.File, first.Offset, last.Offset+last.Length-first.Offset)
	return tuple, rest, nil
}

func numericTupleLiteral(tokens []tok.Token) (*ast.TupleLiteral, []tok.Token, error) {
	return (&parserContext{}).numericTupleLiteral(tokens)
}
