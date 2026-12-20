package parse

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
)

// The same block can be visited first as an optional call block and then
// as switch cases. Share failed nested switches as well as the ordinary
// expression successes, so malformed nesting does not double work per level.
type switchParse struct {
	boundaries map[*tok.Token]bool
	failures   map[rangeKey]switchFailure
}

type switchFailure struct {
	rest []tok.Token
	err  error
}

// Record only locations actually reached by the optional call-block or
// switch-case-list productions. In particular, an arbitrary block expression
// after a bare return, break or continue is not a switch boundary.
func (ctx *parserContext) switchBrace(tokens []tok.Token) ([]tok.Token, bool) {
	rest, ok := OpenBrace(tokens)
	if ok {
		ctx.switches.boundaries[&ctx.skipComments(tokens)[0]] = true
	}
	return rest, ok
}

// switch_expression = "switch" expression "{" switch_case { switch_case } [ switch_else_block ] "}" .

func (ctx parserContext) SwitchExpression(tokens []tok.Token) (*ast.SwitchExpression, []tok.Token, error) {
	remainder := ctx.skipTrivia(tokens)
	if ctx.peek(remainder).Type != tok.TokKwSwitch {
		return nil, tokens, ErrNoMatch
	}
	// A private context copy scopes this state to the outer switch.
	if ctx.switches == nil {
		ctx.switches = &switchParse{boundaries: make(map[*tok.Token]bool), failures: make(map[rangeKey]switchFailure)}
		// A cached subject must have its matching optional-block records.
		ctx.expressions = make(map[rangeKey]expressionResult)
	}
	key := rangeKey{&remainder[0], len(remainder), cap(remainder)}
	if failure, ok := ctx.switches.failures[key]; ok {
		return nil, failure.rest, failure.err
	}
	sw, rest, err := ctx.parseSwitch(remainder)
	if err != nil {
		ctx.switches.failures[key] = switchFailure{rest, err}
	}
	return sw, rest, err
}

func (ctx *parserContext) parseSwitch(remainder []tok.Token) (*ast.SwitchExpression, []tok.Token, error) {
	first := remainder[0]
	remainder = remainder[1:]

	subject, rest, err := ctx.Expression(remainder)
	if err == ErrNoMatch {
		return nil, rest, ctx.errorExpecting("expression", rest)
	}
	var failed []tok.Token
	if err == nil {
		expr, tail, e := ctx.switchCases(first, subject, rest)
		if e == nil {
			return expr, tail, nil
		}
		if _, ok := OpenBrace(rest); ok {
			failed = tail
		}
		err = e
	}
	// Prefer the longest complete subject, but only if its following
	// block is a case list, not a later call's optional function block.
	starts := ctx.switchBoundaries(remainder[:len(remainder)-len(rest)])
	for i := len(starts) - 1; i >= 0; i-- {
		start := starts[i]
		bounded, tail, e := ctx.Expression(remainder[:start])
		if e != nil || len(ctx.skipComments(tail)) != 0 {
			continue
		}
		sw, tail, e := ctx.switchCases(first, bounded, remainder[start:])
		if e == nil {
			return sw, tail, nil
		}
		if failed == nil {
			failed, err = tail, e
		}
	}
	if failed != nil {
		rest = failed
	}
	return nil, rest, err
}

func (ctx *parserContext) switchCases(first tok.Token, subject ast.Expression, remainder []tok.Token) (*ast.SwitchExpression, []tok.Token, error) {

	// A nested switch can itself have taken the enclosing case block
	// after accepting an optional block on its subject.
	var found bool
	if remainder, found = ctx.switchBrace(remainder); !found {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokOpenBrace, remainder)
	}

	remainder = ctx.skipTrivia(remainder)

	firstCase, remainder, err := ctx.SwitchCase(remainder)
	if err == ErrNoMatch {
		return nil, remainder, ctx.errorExpecting("switch case", remainder)
	} else if err != nil {
		return nil, remainder, err
	}

	cases := []*ast.SwitchCase{firstCase}
	remainder = ctx.skipTrivia(remainder)

	for {
		if ctx.peek(ctx.skipTrivia(remainder)).Type == tok.TokKwElse || ctx.peek(ctx.skipTrivia(remainder)).Type == tok.TokCloseBrace {
			break
		}

		nextCase, remainder2, err := ctx.SwitchCase(remainder)
		if err == ErrNoMatch {
			break
		} else if err != nil {
			return nil, remainder2, err
		}

		cases = append(cases, nextCase)
		remainder = ctx.skipTrivia(remainder2)
	}

	var elseBlock *ast.FunctionBlock
	if elseBlock, remainder, err = ctx.SwitchElseBlock(remainder); err != nil && err != ErrNoMatch {
		return nil, remainder, err
	}

	remainder = ctx.skipTrivia(remainder)
	last := ctx.peek(remainder)
	if remainder, found = CloseBrace(remainder); !found {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokCloseBrace, remainder)
	}

	expr := ast.NewSwitchExpression(subject, cases, elseBlock)
	expr.SetPos(first.File, first.Offset, last.Offset+last.Length-first.Offset)
	return expr, remainder, nil
}

// Exclude optional blocks inside arguments and case bodies. Each bounded
// expression retry has its own memo key.
func (ctx *parserContext) switchBoundaries(tokens []tok.Token) []int {
	depth := 0
	var starts []int
	for i, token := range tokens {
		switch token.Type {
		case tok.TokOpenBrace, tok.TokOpenParen, tok.TokOpenBracket:
			if depth == 0 && ctx.switches.boundaries[&tokens[i]] {
				starts = append(starts, i)
			}
			depth++
		case tok.TokCloseBrace, tok.TokCloseParen, tok.TokCloseBracket:
			depth--
		}
	}
	return starts
}

// switch_case = match_condition function_block .

func (ctx *parserContext) SwitchCase(tokens []tok.Token) (*ast.SwitchCase, []tok.Token, error) {
	condition, remainder, err := ctx.MatchCondition(tokens)
	if err != nil {
		return nil, remainder, err
	}

	body, remainder, err := ctx.FunctionBlock(ctx.skipTrivia(remainder))
	if err == ErrNoMatch {
		return nil, remainder, ctx.errorExpecting("function block", remainder)
	} else if err != nil {
		return nil, remainder, err
	}

	return ast.NewSwitchCase(condition, body), remainder, nil
}

// switch_else_block = "else" function_block .

func (ctx *parserContext) SwitchElseBlock(tokens []tok.Token) (*ast.FunctionBlock, []tok.Token, error) {
	remainder := ctx.skipTrivia(tokens)
	if ctx.peek(remainder).Type != tok.TokKwElse {
		return nil, tokens, ErrNoMatch
	}
	remainder = remainder[1:]

	body, remainder, err := ctx.FunctionBlock(ctx.skipTrivia(remainder))
	if err == ErrNoMatch {
		return nil, remainder, ctx.errorExpecting("function block", remainder)
	} else if err != nil {
		return nil, remainder, err
	}

	return body, remainder, nil
}

// match_condition = list_match | pattern .

func (ctx *parserContext) MatchCondition(tokens []tok.Token) (ast.MatchCondition, []tok.Token, error) {
	pattern, remainder, err := ctx.Pattern(tokens)
	if err != nil {
		return nil, remainder, err
	}

	matchElement, ok := pattern.(ast.MatchElement)
	if !ok {
		return pattern, remainder, nil
	}

	remainder2, found := Comma(remainder)
	if !found {
		return pattern, remainder, nil
	}

	return ctx.listMatchTail(matchElement, remainder2)
}

// list_match = match_element "," match_element { "," match_element } .

func (ctx *parserContext) ListMatch(tokens []tok.Token) (*ast.ListMatch, []tok.Token, error) {
	first, remainder, err := ctx.MatchElement(tokens)
	if err != nil {
		return nil, remainder, err
	}

	remainder2, found := Comma(remainder)
	if !found {
		return nil, tokens, ErrNoMatch
	}

	return ctx.listMatchTail(first, remainder2)
}

func (ctx *parserContext) listMatchTail(first ast.MatchElement, tokens []tok.Token) (*ast.ListMatch, []tok.Token, error) {
	remainder := tokens

	second, remainder, err := ctx.MatchElement(remainder)
	if err == ErrNoMatch {
		return nil, remainder, ctx.errorExpecting("match element", remainder)
	} else if err != nil {
		return nil, remainder, err
	}

	elements := []ast.MatchElement{first, second}

	for {
		remainder2, found := Comma(remainder)
		if !found {
			break
		}

		next, remainder3, err := ctx.MatchElement(remainder2)
		if err == ErrNoMatch {
			return nil, remainder2, ctx.errorExpecting("match element", remainder2)
		} else if err != nil {
			return nil, remainder3, err
		}

		elements = append(elements, next)
		remainder = remainder3
	}

	return ast.NewListMatch(elements), remainder, nil
}

// match_element = constant | range | inferred_error_type | type_reference .

func (ctx *parserContext) MatchElement(tokens []tok.Token) (ast.MatchElement, []tok.Token, error) {
	if rangeExpr, remainder, err := ctx.Range(tokens); err == nil {
		return rangeExpr, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if inferredErrorType, remainder, err := ctx.InferredErrorType(tokens); err == nil {
		return inferredErrorType, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if typeReference, remainder, err := ctx.TypeReference(tokens); err == nil {
		return typeReference, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if constant, remainder, err := ctx.Constant(tokens); err == nil {
		return constant, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	return nil, tokens, ErrNoMatch
}

// pattern = wildcard_pattern | pattern_match | match_element .

func (ctx *parserContext) Pattern(tokens []tok.Token) (ast.Pattern, []tok.Token, error) {
	if wildcard, remainder, err := ctx.WildcardPattern(tokens); err == nil {
		return wildcard, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if patternMatch, remainder, err := ctx.PatternMatch(tokens); err == nil {
		return patternMatch, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if matchElement, remainder, err := ctx.MatchElement(tokens); err == nil {
		switch value := matchElement.(type) {
		case *ast.Constant:
			return value, remainder, nil
		case *ast.Range:
			return value, remainder, nil
		case *ast.InferredErrorType:
			return value, remainder, nil
		case *ast.TypeReference:
			return value, remainder, nil
		default:
			return nil, remainder, ctx.errorExpecting("pattern", remainder)
		}
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	return nil, tokens, ErrNoMatch
}

// pattern_match = typed_pattern | structured_match .

func (ctx *parserContext) PatternMatch(tokens []tok.Token) (ast.Pattern, []tok.Token, error) {
	if typedPattern, remainder, err := ctx.TypedPattern(tokens); err == nil {
		return typedPattern, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if structuredPattern, remainder, err := ctx.StructuredMatch(tokens); err == nil {
		return structuredPattern, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	return nil, tokens, ErrNoMatch
}

// wildcard_pattern = "_" .

func (ctx *parserContext) WildcardPattern(tokens []tok.Token) (*ast.WildcardPattern, []tok.Token, error) {
	identifier, remainder, err := ctx.Identifier(tokens)
	if err != nil {
		return nil, remainder, err
	}

	if identifier.Name != "_" {
		return nil, tokens, ErrNoMatch
	}

	return ast.NewWildcardPattern(identifier), remainder, nil
}

// typed_pattern = type_reference structured_match .

func (ctx *parserContext) TypedPattern(tokens []tok.Token) (*ast.TypedPattern, []tok.Token, error) {
	typeReference, remainder, err := ctx.TypeReference(tokens)
	if err != nil {
		return nil, remainder, err
	}

	remainder = ctx.skipTrivia(remainder)
	switch ctx.peek(remainder).Type {
	case tok.TokOpenParen, tok.TokOpenBracket:
	default:
		return nil, tokens, ErrNoMatch
	}

	pattern, remainder, err := ctx.StructuredMatch(remainder)
	if err != nil {
		return nil, remainder, err
	}

	return ast.NewTypedPattern(typeReference, pattern), remainder, nil
}

// structured_match = labeled_pattern | tuple_pattern | array_pattern .

func (ctx *parserContext) StructuredMatch(tokens []tok.Token) (ast.Pattern, []tok.Token, error) {
	if labeledPattern, remainder, err := ctx.LabeledPattern(tokens); err == nil {
		return labeledPattern, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if tuplePattern, remainder, err := ctx.TuplePattern(tokens); err == nil {
		return tuplePattern, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if arrayPattern, remainder, err := ctx.ArrayPattern(tokens); err == nil {
		return arrayPattern, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	return nil, tokens, ErrNoMatch
}

// labeled_pattern = "(" identifier ":" pattern { "," identifier ":" pattern } ")" .

func (ctx *parserContext) LabeledPattern(tokens []tok.Token) (*ast.LabeledPattern, []tok.Token, error) {
	remainder, found := OpenParen(tokens)
	if !found {
		return nil, tokens, ErrNoMatch
	}

	member, remainder, err := ctx.labeledPatternMember(remainder)
	if err == ErrNoMatch {
		return nil, tokens, ErrNoMatch
	} else if err != nil {
		return nil, remainder, err
	}

	members := []*ast.LabeledPatternMember{member}
	for {
		remainder2, found := Comma(remainder)
		if !found {
			break
		}

		member, remainder, err = ctx.labeledPatternMember(remainder2)
		if err == ErrNoMatch {
			return nil, remainder2, ctx.errorExpecting("labeled pattern member", remainder2)
		} else if err != nil {
			return nil, remainder, err
		}
		members = append(members, member)
	}

	if remainder, found = CloseParen(remainder); !found {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokCloseParen, remainder)
	}

	return ast.NewLabeledPattern(members), remainder, nil
}

func (ctx *parserContext) labeledPatternMember(tokens []tok.Token) (*ast.LabeledPatternMember, []tok.Token, error) {
	label, remainder, err := ctx.Identifier(tokens)
	if err != nil {
		return nil, remainder, err
	}

	remainder2, found := Colon(remainder)
	if !found {
		return nil, tokens, ErrNoMatch
	}

	pattern, remainder, err := ctx.Pattern(remainder2)
	if err != nil {
		return nil, remainder, err
	}

	return ast.NewLabeledPatternMember(label, pattern), remainder, nil
}

// tuple_pattern = "(" pattern { "," pattern } ")" .

func (ctx *parserContext) TuplePattern(tokens []tok.Token) (*ast.TuplePattern, []tok.Token, error) {
	remainder, found := OpenParen(tokens)
	if !found {
		return nil, tokens, ErrNoMatch
	}

	first, remainder, err := ctx.Pattern(remainder)
	if err != nil {
		return nil, remainder, err
	}

	elements := []ast.Pattern{first}
	for {
		remainder2, found := Comma(remainder)
		if !found {
			break
		}

		next, remainder3, err := ctx.Pattern(remainder2)
		if err == ErrNoMatch {
			return nil, remainder2, ctx.errorExpecting("pattern", remainder2)
		} else if err != nil {
			return nil, remainder3, err
		}

		elements = append(elements, next)
		remainder = remainder3
	}

	if remainder, found = CloseParen(remainder); !found {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokCloseParen, remainder)
	}

	return ast.NewTuplePattern(elements), remainder, nil
}

// array_pattern = "[" [ pattern { "," pattern } [ "," "..." ] | "..." ] "]" .

func (ctx *parserContext) ArrayPattern(tokens []tok.Token) (*ast.ArrayPattern, []tok.Token, error) {
	remainder, found := OpenBracket(tokens)
	if !found {
		return nil, tokens, ErrNoMatch
	}

	if remainder, found = CloseBracket(remainder); found {
		return ast.NewArrayPattern(nil, false), remainder, nil
	}

	hasRest := false
	if remainder, found = ctx.expectFunc(tok.TokOpRest)(remainder); found {
		hasRest = true
		if remainder, found = CloseBracket(remainder); !found {
			return nil, remainder, ctx.errorExpectingTokenType(tok.TokCloseBracket, remainder)
		}
		return ast.NewArrayPattern(nil, hasRest), remainder, nil
	}

	first, remainder, err := ctx.Pattern(remainder)
	if err != nil {
		return nil, remainder, err
	}

	elements := []ast.Pattern{first}
	for {
		remainder2, found := Comma(remainder)
		if !found {
			break
		}

		if remainder3, found := ctx.expectFunc(tok.TokOpRest)(remainder2); found {
			remainder = remainder3
			hasRest = true
			break
		}

		next, remainder3, err := ctx.Pattern(remainder2)
		if err == ErrNoMatch {
			return nil, remainder2, ctx.errorExpecting("pattern", remainder2)
		} else if err != nil {
			return nil, remainder3, err
		}

		elements = append(elements, next)
		remainder = remainder3
	}

	if remainder, found = CloseBracket(remainder); !found {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokCloseBracket, remainder)
	}

	return ast.NewArrayPattern(elements, hasRest), remainder, nil
}

func SwitchExpression(tokens []tok.Token) (*ast.SwitchExpression, []tok.Token, error) {
	return (&parserContext{}).SwitchExpression(tokens)
}

func SwitchCase(tokens []tok.Token) (*ast.SwitchCase, []tok.Token, error) {
	return (&parserContext{}).SwitchCase(tokens)
}

func SwitchElseBlock(tokens []tok.Token) (*ast.FunctionBlock, []tok.Token, error) {
	return (&parserContext{}).SwitchElseBlock(tokens)
}

func MatchCondition(tokens []tok.Token) (ast.MatchCondition, []tok.Token, error) {
	return (&parserContext{}).MatchCondition(tokens)
}

func ListMatch(tokens []tok.Token) (*ast.ListMatch, []tok.Token, error) {
	return (&parserContext{}).ListMatch(tokens)
}

func listMatchTail(first ast.MatchElement, tokens []tok.Token) (*ast.ListMatch, []tok.Token, error) {
	return (&parserContext{}).listMatchTail(first, tokens)
}

func MatchElement(tokens []tok.Token) (ast.MatchElement, []tok.Token, error) {
	return (&parserContext{}).MatchElement(tokens)
}

func Pattern(tokens []tok.Token) (ast.Pattern, []tok.Token, error) {
	return (&parserContext{}).Pattern(tokens)
}

func PatternMatch(tokens []tok.Token) (ast.Pattern, []tok.Token, error) {
	return (&parserContext{}).PatternMatch(tokens)
}

func WildcardPattern(tokens []tok.Token) (*ast.WildcardPattern, []tok.Token, error) {
	return (&parserContext{}).WildcardPattern(tokens)
}

func TypedPattern(tokens []tok.Token) (*ast.TypedPattern, []tok.Token, error) {
	return (&parserContext{}).TypedPattern(tokens)
}

func StructuredMatch(tokens []tok.Token) (ast.Pattern, []tok.Token, error) {
	return (&parserContext{}).StructuredMatch(tokens)
}

func LabeledPattern(tokens []tok.Token) (*ast.LabeledPattern, []tok.Token, error) {
	return (&parserContext{}).LabeledPattern(tokens)
}

func labeledPatternMember(tokens []tok.Token) (*ast.LabeledPatternMember, []tok.Token, error) {
	return (&parserContext{}).labeledPatternMember(tokens)
}

func TuplePattern(tokens []tok.Token) (*ast.TuplePattern, []tok.Token, error) {
	return (&parserContext{}).TuplePattern(tokens)
}

func ArrayPattern(tokens []tok.Token) (*ast.ArrayPattern, []tok.Token, error) {
	return (&parserContext{}).ArrayPattern(tokens)
}
