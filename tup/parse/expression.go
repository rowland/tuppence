package parse

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
)

// expression = try_expression
//            | binary_expression
//            | unary_expression .

func (ctx *parserContext) Expression(tokens []tok.Token) (expr ast.Expression, remainder []tok.Token, err error) {
	if ctx.expressions == nil {
		ctx.expressions = make(map[rangeKey]expressionResult)
		defer func() { ctx.expressions = nil }()
	}
	if len(tokens) == 0 {
		return ctx.expressionUncached(tokens)
	}
	key := rangeKey{&tokens[0], len(tokens), cap(tokens), ctx.controlHeader}
	if result, ok := ctx.expressions[key]; ok {
		return result.expression, result.remainder, nil
	}
	expr, remainder, err = ctx.expressionUncached(tokens)
	if err == nil {
		ctx.expressions[key] = expressionResult{expr, remainder}
	}
	return
}

func (ctx *parserContext) expressionUncached(tokens []tok.Token) (expr ast.Expression, remainder []tok.Token, err error) {
	// fmt.Println("Expression", tok.Types(tokens))
	if tryExpr, remainder, err := ctx.TryExpression(tokens); err == nil {
		return tryExpr, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if binaryExpr, remainder, err := ctx.BinaryExpression(tokens); err == nil {
		return binaryExpr, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	// fmt.Println("UnaryExpression", tokens)
	if unaryExpr, remainder, err := ctx.UnaryExpression(tokens); err == nil {
		return unaryExpr, remainder, nil
	} else if err != ErrNoMatch {
		return nil, tokens, err
	}

	return nil, tokens, ErrNoMatch
}

// try_expression = "try" expression .

func (ctx *parserContext) TryExpression(tokens []tok.Token) (expr *ast.TryExpression, remainder []tok.Token, err error) {
	// fmt.Println("TryExpression", tokens)
	remainder = ctx.skipTrivia(tokens)

	if ctx.peek(remainder).Type != tok.TokKwTry {
		return nil, tokens, ErrNoMatch
	}
	remainder = remainder[1:]

	var expression ast.Expression
	if expression, remainder, err = ctx.Expression(remainder); err == ErrNoMatch {
		return nil, remainder, ctx.errorExpecting("expression", remainder)
	} else if err != nil {
		return nil, remainder, err
	}

	first, last := ctx.binarySpan(tokens, remainder)
	expr = ast.NewTryExpression(expression)
	expr.SetPos(first.File, first.Offset, last.Offset+last.Length-first.Offset)
	return expr, remainder, nil
}

// binary_expression = chained_expression .

func (ctx *parserContext) BinaryExpression(tokens []tok.Token) (expr ast.Expression, remainder []tok.Token, err error) {
	// fmt.Println("BinaryExpression", tokens)
	return ctx.ChainedExpression(tokens)
}

// chained_expression = logical_or_expression { "|>" function_call } .

func (ctx *parserContext) ChainedExpression(tokens []tok.Token) (expr ast.Expression, remainder []tok.Token, err error) {
	// fmt.Println("ChainedExpression", tokens)
	remainder = ctx.skipTrivia(tokens)

	var initial ast.Expression
	if initial, remainder, err = ctx.LogicalOrExpression(remainder); err == ErrNoMatch {
		return nil, tokens, err
	} else if err != nil {
		return nil, remainder, err
	}

	var functionCalls []*ast.FunctionCall

	for {
		var found bool
		if remainder, found = PipeOp(remainder); !found {
			break
		}

		var functionCall *ast.FunctionCall
		if functionCall, remainder, err = ctx.FunctionCall(remainder); err != nil {
			return nil, remainder, err
		}
		functionCalls = append(functionCalls, functionCall)
	}

	if len(functionCalls) == 0 {
		return initial, remainder, nil
	}

	return ast.NewChainedExpression(initial, functionCalls), remainder, nil
}

// logical_or_expression = logical_and_expression { logical_or_op logical_and_expression } .

func (ctx *parserContext) LogicalOrExpression(tokens []tok.Token) (expr ast.Expression, remainder []tok.Token, err error) {
	// fmt.Println("LogicalOrExpression", tokens)
	var initial ast.Expression
	if initial, remainder, err = ctx.LogicalAndExpression(tokens); err == ErrNoMatch {
		return nil, tokens, err
	} else if err != nil {
		return nil, remainder, err
	}

	operands := []ast.Expression{initial}
	for {
		var found bool
		if remainder, found = LogicalOrOp(remainder); !found {
			break
		}

		var operand ast.Expression
		if operand, remainder, err = ctx.LogicalAndExpression(remainder); err == ErrNoMatch {
			return nil, remainder, ctx.errorExpecting("expression", remainder)
		} else if err != nil {
			return nil, remainder, err
		}

		operands = append(operands, operand)
	}

	if len(operands) == 1 {
		return operands[0], remainder, nil
	}

	return ast.NewLogicalOrExpression(operands), remainder, nil
}

// logical_and_expression = comparison_expression { logical_and_op comparison_expression } .

func (ctx *parserContext) LogicalAndExpression(tokens []tok.Token) (expr ast.Expression, remainder []tok.Token, err error) {
	// fmt.Println("LogicalAndExpression", tokens)
	var initial ast.Expression
	if initial, remainder, err = ctx.ComparisonExpression(tokens); err == ErrNoMatch {
		return nil, tokens, err
	} else if err != nil {
		return nil, remainder, err
	}

	operands := []ast.Expression{initial}
	for {
		var found bool
		if remainder, found = LogicalAndOp(remainder); !found {
			break
		}

		var operand ast.Expression
		if operand, remainder, err = ctx.ComparisonExpression(remainder); err == ErrNoMatch {
			return nil, remainder, ctx.errorExpecting("expression", remainder)
		} else if err != nil {
			return nil, remainder, err
		}

		operands = append(operands, operand)
	}

	if len(operands) == 1 {
		return operands[0], remainder, nil
	}

	return ast.NewLogicalAndExpression(operands), remainder, nil
}

// comparison_expression = add_sub_expression [ type_comparison_tail | relational_comparison_tail ] .

func (ctx *parserContext) ComparisonExpression(tokens []tok.Token) (expr ast.Expression, remainder []tok.Token, err error) {
	// fmt.Println("ComparisonExpression", tokens)
	var left ast.Expression
	if left, remainder, err = ctx.AddSubExpression(tokens); err == ErrNoMatch {
		return nil, tokens, err
	} else if err != nil {
		return nil, remainder, err
	}

	var typeComparison ast.Expression
	if typeComparison, remainder, err = ctx.TypeComparisonTail(left, remainder); err == nil {
		return typeComparison, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	var relationalComparison ast.Expression
	if relationalComparison, remainder, err = ctx.RelationalComparisonTail(left, remainder); err == nil {
		first := ctx.skipTrivia(tokens)[0]
		last := tokens[len(tokens)-len(remainder)-1]
		relationalComparison.(*ast.RelationalComparison).SetPos(first.File, first.Offset, last.Offset+last.Length-first.Offset)
		return relationalComparison, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	return left, remainder, nil
}

// add_sub_expression = mul_div_expression { add_sub_op mul_div_expression } .

func (ctx *parserContext) AddSubExpression(tokens []tok.Token) (expr ast.Expression, remainder []tok.Token, err error) {
	// fmt.Println("AddSubExpression", tokens)
	var left ast.Expression
	if left, remainder, err = ctx.MulDivExpression(tokens); err == ErrNoMatch {
		return nil, tokens, err
	} else if err != nil {
		return nil, remainder, err
	}

	// Parse { add_sub_op mul_div_expression }
	for {
		op, remainder2, match := ctx.AddSubOp(remainder)
		if !match {
			return left, remainder, nil // no tail => done
		}

		var right ast.Expression
		if right, remainder, err = ctx.MulDivExpression(remainder2); err == ErrNoMatch {
			return nil, remainder, ctx.errorExpecting("expression", remainder2)
		} else if err != nil {
			return nil, remainder, err
		}

		first, last := ctx.binarySpan(tokens, remainder)
		combined := ast.NewAddSubExpression(left, op, right)
		combined.SetPos(first.File, first.Offset, last.Offset+last.Length-first.Offset)
		left = combined
	}
}

func (ctx *parserContext) binarySpan(tokens, remainder []tok.Token) (tok.Token, tok.Token) {
	// Some operand parsers consume trailing trivia while looking ahead.
	end := len(tokens) - len(remainder)
	for tokens[end-1].Type == tok.TokComment || tokens[end-1].Type == tok.TokEOL {
		end--
	}
	last := tokens[end-1]
	first := ctx.skipTrivia(tokens)[0]
	return first, last
}

// mul_div_expression = pow_expression { mul_div_op pow_expression } .

func (ctx *parserContext) MulDivExpression(tokens []tok.Token) (expr ast.Expression, remainder []tok.Token, err error) {
	// fmt.Println("MulDivExpression", tokens)
	var left ast.Expression
	if left, remainder, err = ctx.PowExpression(tokens); err == ErrNoMatch {
		return nil, tokens, err
	} else if err != nil {
		return nil, remainder, err
	}

	// Parse { mul_div_op pow_expression }
	for {
		op, remainder2, match := ctx.MulDivOp(remainder)
		if !match {
			return left, remainder, nil // no tail => done
		}

		var right ast.Expression
		if right, remainder, err = ctx.PowExpression(remainder2); err == ErrNoMatch {
			return nil, remainder, ctx.errorExpecting("expression", remainder2)
		} else if err != nil {
			return nil, remainder, err
		}

		first, last := ctx.binarySpan(tokens, remainder)
		combined := ast.NewMulDivExpression(left, op, right)
		combined.SetPos(first.File, first.Offset, last.Offset+last.Length-first.Offset)
		left = combined
	}
}

// pow_expression = unary_expression { "^" unary_expression } .

func (ctx *parserContext) PowExpression(tokens []tok.Token) (expr ast.Expression, remainder []tok.Token, err error) {
	// fmt.Println("PowExpression", tokens)
	var left ast.Expression
	if left, remainder, err = ctx.UnaryExpression(tokens); err == ErrNoMatch {
		return nil, tokens, err
	} else if err != nil {
		return nil, remainder, err
	}

	operands := []ast.Expression{left}

	for {
		var found bool
		if remainder, found = PowOp(remainder); !found {
			break
		}

		var operand ast.Expression
		if operand, remainder, err = ctx.UnaryExpression(remainder); err == ErrNoMatch {
			return nil, remainder, ctx.errorExpecting("expression", remainder)
		} else if err != nil {
			return nil, remainder, err
		}

		operands = append(operands, operand)
	}

	if len(operands) == 1 {
		return operands[0], remainder, nil
	}

	return ast.NewPowExpression(operands), remainder, nil
}

// unary_expression = try_expression
//                  | prefixed_unary_expression
//                  | primary_expression .

func (ctx *parserContext) UnaryExpression(tokens []tok.Token) (expr ast.Expression, remainder []tok.Token, err error) {
	remainder = ctx.skipTrivia(tokens)

	if tryExpression, remainder, err := ctx.TryExpression(remainder); err == nil {
		return tryExpression, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if unaryExpression, remainder, err := ctx.PrefixedUnaryExpression(remainder); err == nil {
		return unaryExpression, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if primaryExpression, remainder, err := ctx.PrimaryExpression(remainder); err == nil {
		return primaryExpression, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	return nil, tokens, ErrNoMatch
}

// prefixed_unary_expression = unary_op negatable_expression .

func (ctx *parserContext) PrefixedUnaryExpression(tokens []tok.Token) (expr *ast.UnaryExpression, remainder []tok.Token, err error) {
	// fmt.Println("PrefixedUnaryExpression", tokens)
	operator, remainder, match := ctx.UnaryOp(tokens)
	if !match {
		return nil, tokens, ErrNoMatch
	}

	var expression ast.Expression
	if expression, remainder, err = ctx.NegatableExpression(remainder); err != nil {
		return nil, remainder, err
	}

	expr = ast.NewUnaryExpression(operator, expression)
	first := ctx.skipTrivia(tokens)[0]
	last := tokens[len(tokens)-len(remainder)-1]
	expr.SetPos(first.File, first.Offset, last.Offset+last.Length-first.Offset)
	return expr, remainder, nil
}

// negatable_expression = negatable_postfix_expression .

func (ctx *parserContext) NegatableExpression(tokens []tok.Token) (expr ast.Expression, remainder []tok.Token, err error) {
	return ctx.postfixExpression(tokens, ctx.negatablePostfixBaseExpression, true)
}

// primary_expression = postfix_expression .

func (ctx *parserContext) PrimaryExpression(tokens []tok.Token) (expr ast.Expression, remainder []tok.Token, err error) {
	return ctx.postfixExpression(tokens, ctx.postfixBaseExpression, true)
}

// postfix_expression = postfix_base_expression { postfix_tail }
//                    | type_identifier member_access_tail { postfix_tail } .
//
// The current expression is folded left-to-right through each matched tail, so
// `a.b[0](x)` becomes a chain of AST nodes rooted in the most recently matched tail.

func (ctx *parserContext) postfixExpression(tokens []tok.Token, base func([]tok.Token) (ast.Expression, []tok.Token, error), allowTypeMemberAccess bool) (expr ast.Expression, remainder []tok.Token, err error) {
	return ctx.postfixExpressionWithTails(tokens, base, allowTypeMemberAccess, ctx.postfixTail)
}

func (ctx *parserContext) postfixExpressionWithTails(
	tokens []tok.Token,
	base func([]tok.Token) (ast.Expression, []tok.Token, error),
	allowTypeMemberAccess bool,
	nextTail func(ast.Expression, []tok.Token) (ast.Expression, []tok.Token, error),
) (expr ast.Expression, remainder []tok.Token, err error) {
	if allowTypeMemberAccess {
		if expr, remainder, err = ctx.typeMemberAccessExpression(tokens); err == nil {
			return ctx.continuePostfixExpression(expr, tokens, remainder, nextTail)
		} else if err != ErrNoMatch {
			return nil, remainder, err
		}
	}

	if expr, remainder, err = base(tokens); err != nil {
		return nil, remainder, err
	}

	return ctx.continuePostfixExpression(expr, tokens, remainder, nextTail)
}

// postfix_expression = postfix_base_expression { postfix_tail } .
// continuePostfixExpression parses the repeated postfix_tail portion by
// wrapping the current expression in each matched tail node, left-to-right.

func (ctx *parserContext) continuePostfixExpression(
	expr ast.Expression,
	tokens []tok.Token,
	remainder []tok.Token,
	nextTail func(ast.Expression, []tok.Token) (ast.Expression, []tok.Token, error),
) (ast.Expression, []tok.Token, error) {
	for {
		if nextExpr, remainder2, err := nextTail(expr, remainder); err == nil {
			if access, ok := nextExpr.(*ast.MemberAccess); ok {
				// Use the source tokens: grouping parentheses may be absent
				// from the receiver AST.
				first := ctx.skipTrivia(tokens)[0]
				last := tokens[len(tokens)-len(remainder2)-1]
				access.SetPos(first.File, first.Offset, last.Offset+last.Length-first.Offset)
			} else if index, ok := nextExpr.(*ast.IndexedAccess); ok {
				first := ctx.skipTrivia(tokens)[0]
				last := tokens[len(tokens)-len(remainder2)-1]
				index.SetPos(first.File, first.Offset, last.Offset+last.Length-first.Offset)
			} else if call, ok := nextExpr.(*ast.FunctionCall); ok {
				// Block lookahead may have consumed trivia after the call.
				end := len(tokens) - len(remainder2)
				for tokens[end-1].Type == tok.TokComment || tokens[end-1].Type == tok.TokEOL {
					end--
				}
				first, last := ctx.skipTrivia(tokens)[0], tokens[end-1]
				call.SetPos(first.File, first.Offset, last.Offset+last.Length-first.Offset)
			}
			expr = nextExpr
			remainder = remainder2
			continue
		} else if err != ErrNoMatch {
			return nil, remainder2, err
		}

		break
	}

	return expr, remainder, nil
}

// postfix_tail = function_call_tail
//              | member_access_tail
//              | tuple_update_tail
//              | safe_indexed_access_tail
//              | indexed_access_tail .

func (ctx *parserContext) postfixTail(expr ast.Expression, tokens []tok.Token) (ast.Expression, []tok.Token, error) {
	return ctx.matchPostfixTail(expr, tokens, true, true)
}

// function_call_tail
// | member_access_tail
// | safe_indexed_access_tail
// | indexed_access_tail .
//
// This subset is used while parsing the receiver of tuple_update_expression.

func (ctx *parserContext) postfixTailWithoutTupleUpdate(expr ast.Expression, tokens []tok.Token) (ast.Expression, []tok.Token, error) {
	return ctx.matchPostfixTail(expr, tokens, true, false)
}

// member_access_tail
// | safe_indexed_access_tail
// | indexed_access_tail .
//
// This subset is used while discovering a function-call receiver, so the first
// function_call_tail is left for FunctionCall(...) itself to consume.

func (ctx *parserContext) callableReceiverTail(expr ast.Expression, tokens []tok.Token) (ast.Expression, []tok.Token, error) {
	return ctx.matchPostfixTail(expr, tokens, false, false)
}

func (ctx *parserContext) matchPostfixTail(expr ast.Expression, tokens []tok.Token, includeFunctionCall bool, includeTupleUpdate bool) (ast.Expression, []tok.Token, error) {
	if includeFunctionCall {
		if functionCall, remainder2, err := ctx.functionCallTail(expr, tokens); err == nil {
			return functionCall, remainder2, nil
		} else if err != ErrNoMatch {
			return nil, remainder2, err
		}
	}

	if memberAccess, remainder2, err := ctx.memberAccessTail(expr, tokens); err == nil {
		return memberAccess, remainder2, nil
	} else if err != ErrNoMatch {
		return nil, remainder2, err
	}

	if safeIndexedAccess, remainder2, err := ctx.safeIndexedAccessTail(expr, tokens); err == nil {
		return safeIndexedAccess, remainder2, nil
	} else if err != ErrNoMatch {
		return nil, remainder2, err
	}

	if indexedAccess, remainder2, err := ctx.indexedAccessTail(expr, tokens); err == nil {
		return indexedAccess, remainder2, nil
	} else if err != ErrNoMatch {
		return nil, remainder2, err
	}

	if includeTupleUpdate {
		if tupleUpdateExpression, remainder2, err := ctx.tupleUpdateTail(expr, tokens); err == nil {
			return tupleUpdateExpression, remainder2, nil
		} else if err != ErrNoMatch {
			return nil, remainder2, err
		}
	}

	return nil, tokens, ErrNoMatch
}

// postfix_base_expression = "(" expression ")"
//                         | block
//                         | if_expression
//                         | switch_expression
//                         | for_expression
//                         | inline_for_expression
//                         | array_function_call
//                         | import_expression
//                         | typeof_expression
//                         | meta_expression
//                         | type_constructor_call
//                         | return_expression
//                         | break_expression
//                         | continue_expression
//                         | range
//                         | function_identifier
//                         | it_expression
//                         | identifier
//                         | literal .
//
// The parser currently implements the forms listed below and leaves the others
// as explicit follow-up work in the stacked postfix refactor.

func (ctx *parserContext) postfixBaseExpression(tokens []tok.Token) (expr ast.Expression, remainder []tok.Token, err error) {
	return ctx.postfixBaseExpressionWithRange(tokens, true)
}

func (ctx *parserContext) postfixBaseExpressionWithoutRange(tokens []tok.Token) (expr ast.Expression, remainder []tok.Token, err error) {
	return ctx.postfixBaseExpressionWithRange(tokens, false)
}

func (ctx *parserContext) postfixBaseExpressionWithRange(tokens []tok.Token, includeRange bool) (expr ast.Expression, remainder []tok.Token, err error) {
	// Range must be attempted before parenthesized and other shared bases.
	// Otherwise `(a + b)..c` commits to the grouped expression and leaves `..c`.
	if includeRange {
		if rangeExpression, remainder, err := ctx.Range(tokens); err == nil {
			return rangeExpression, remainder, nil
		} else if err != ErrNoMatch {
			return nil, remainder, err
		}
	}

	if expression, remainder, err := ctx.parenthesizedExpression(tokens); err == nil {
		return expression, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if block, remainder, err := ctx.Block(tokens); err == nil {
		return block, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if ifExpression, remainder, err := ctx.IfExpression(tokens); err == nil {
		return ifExpression, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if switchExpression, remainder, err := ctx.SwitchExpression(tokens); err == nil {
		return switchExpression, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if forExpression, remainder, err := ctx.ForExpression(tokens); err == nil {
		return forExpression, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if inlineForExpression, remainder, err := ctx.InlineForExpression(tokens); err == nil {
		return inlineForExpression, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if arrayFunctionCall, remainder, err := ctx.ArrayFunctionCall(tokens); err == nil {
		return arrayFunctionCall, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if importExpression, remainder, err := ctx.ImportExpression(tokens); err == nil {
		return importExpression, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if typeofExpression, remainder, err := ctx.TypeofExpression(tokens); err == nil {
		return typeofExpression, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if metaExpression, remainder, err := ctx.MetaExpression(tokens); err == nil {
		return metaExpression, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if typeConstructorCall, remainder, err := ctx.TypeConstructorCall(tokens); err == nil {
		return typeConstructorCall, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if returnExpression, remainder, err := ctx.ReturnExpression(tokens); err == nil {
		return returnExpression, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if breakExpression, remainder, err := ctx.BreakExpression(tokens); err == nil {
		return breakExpression, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if continueExpression, remainder, err := ctx.ContinueExpression(tokens); err == nil {
		return continueExpression, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if literal, remainder, err := ctx.Literal(tokens); err == nil {
		return literal, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if itExpression, remainder, err := ctx.ItExpression(tokens); err == nil {
		return itExpression, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if functionIdentifier, remainder, err := ctx.FunctionIdentifier(tokens); err == nil {
		return functionIdentifier, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if identifier, remainder, err := ctx.Identifier(tokens); err == nil {
		return ast.NewIdentifier(identifier.Name, identifier.Source, identifier.StartOffset, identifier.Length), remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	return nil, tokens, ErrNoMatch
}

// negatable_postfix_base_expression = "(" expression ")"
//                                   | block
//                                   | function_identifier
//                                   | it_expression
//                                   | identifier
//                                   | literal .

func (ctx *parserContext) negatablePostfixBaseExpression(tokens []tok.Token) (expr ast.Expression, remainder []tok.Token, err error) {
	if expression, remainder, err := ctx.parenthesizedExpression(tokens); err == nil {
		return expression, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if block, remainder, err := ctx.Block(tokens); err == nil {
		return block, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if literal, remainder, err := ctx.Literal(tokens); err == nil {
		return literal, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if itExpression, remainder, err := ctx.ItExpression(tokens); err == nil {
		return itExpression, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if functionIdentifier, remainder, err := ctx.FunctionIdentifier(tokens); err == nil {
		return functionIdentifier, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if identifier, remainder, err := ctx.Identifier(tokens); err == nil {
		return ast.NewIdentifier(identifier.Name, identifier.Source, identifier.StartOffset, identifier.Length), remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	return nil, tokens, ErrNoMatch
}

// type_identifier member_access_tail .

func (ctx *parserContext) typeMemberAccessExpression(tokens []tok.Token) (expr ast.Expression, remainder []tok.Token, err error) {
	var typeIdentifier *ast.TypeIdentifier
	if typeIdentifier, remainder, err = ctx.TypeIdentifier(tokens); err != nil {
		return nil, remainder, err
	}

	return ctx.memberAccessTail(typeIdentifier, remainder)
}

// member_access_tail = "." (field_selector | function_identifier) .

func (ctx *parserContext) memberAccessTail(object ast.Node, tokens []tok.Token) (expr *ast.MemberAccess, remainder []tok.Token, err error) {
	remainder = ctx.skipTrivia(tokens)

	var found bool
	if remainder, found = Dot(remainder); !found {
		return nil, tokens, ErrNoMatch
	}

	var member ast.MemberAccessMember
	if ctx.peek(remainder).Type == tok.TokFuncID {
		name, rest, err := ctx.FunctionIdentifier(remainder)
		if err != nil {
			return nil, rest, err
		}
		return ast.NewMemberAccess(object, name), rest, nil
	}
	if member, remainder, err = ctx.fieldSelector(remainder); err != nil {
		if err == ErrNoMatch {
			if ctx.peek(remainder).Type == tok.TokOpenParen {
				return nil, tokens, ErrNoMatch
			}
			return nil, remainder, ctx.errorExpecting("field name", remainder)
		}
		return nil, remainder, err
	}

	return ast.NewMemberAccess(object, member), remainder, nil
}

// field_selector = identifier | decimal_literal .

func (ctx *parserContext) fieldSelector(tokens []tok.Token) (member ast.MemberAccessMember, remainder []tok.Token, err error) {
	if decimalLiteral, remainder, err := ctx.DecimalLiteral(tokens); err == nil {
		return decimalLiteral, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if identifier, remainder, err := ctx.Identifier(tokens); err == nil {
		return identifier, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	return nil, tokens, ErrNoMatch
}

// indexed_access_tail = "[" index "]" .

func (ctx *parserContext) indexedAccessTail(object ast.Expression, tokens []tok.Token) (expr *ast.IndexedAccess, remainder []tok.Token, err error) {
	remainder = ctx.skipTrivia(tokens)

	var found bool
	if remainder, found = OpenBracket(remainder); !found {
		return nil, tokens, ErrNoMatch
	}

	var index ast.Expression
	if index, remainder, err = ctx.nested().Expression(remainder); err != nil {
		return nil, remainder, err
	}

	if remainder, found = CloseBracket(remainder); !found {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokCloseBracket, remainder)
	}

	return ast.NewIndexedAccess(object, index), remainder, nil
}

// safe_indexed_access_tail = "[" index "]" "!" .

func (ctx *parserContext) safeIndexedAccessTail(object ast.Expression, tokens []tok.Token) (expr *ast.SafeIndexedAccess, remainder []tok.Token, err error) {
	var indexedAccess *ast.IndexedAccess
	if indexedAccess, remainder, err = ctx.indexedAccessTail(object, tokens); err != nil {
		return nil, remainder, err
	}

	var found bool
	if remainder, found = ctx.expectFunc(tok.TokOpNot)(remainder); !found {
		return nil, tokens, ErrNoMatch
	}

	return ast.NewSafeIndexedAccess(object, indexedAccess.Index), remainder, nil
}

// parenthesized_expression = "(" expression ")" .

func (ctx *parserContext) parenthesizedExpression(tokens []tok.Token) (expr ast.Expression, remainder []tok.Token, err error) {
	// fmt.Println("ParenthesizedExpression", tokens)
	remainder = ctx.skipTrivia(tokens)

	var found bool
	if remainder, found = OpenParen(remainder); !found {
		return nil, remainder, ErrNoMatch
	}

	expression, remainder, err := ctx.nested().Expression(remainder)
	if err != nil {
		return nil, remainder, err
	}

	if remainder, found = CloseParen(remainder); !found {
		return nil, remainder, ErrNoMatch
	}

	return expression, remainder, nil
}

// type_comparison_tail = is_op type_predicate .

func (ctx *parserContext) TypeComparisonTail(left ast.Expression, tokens []tok.Token) (expr ast.Expression, remainder []tok.Token, err error) {
	// fmt.Println("TypeComparisonTail", tokens)
	var found bool
	if remainder, found = IsOp(tokens); !found {
		return nil, tokens, ErrNoMatch
	}

	right, remainder, err := ctx.TypePredicate(remainder)
	if err == ErrNoMatch {
		return nil, remainder, ctx.errorExpecting("type predicate", remainder)
	} else if err != nil {
		return nil, remainder, err
	}

	return ast.NewTypeComparison(left, right), remainder, nil
}

// type_predicate = type_reference | inline_union .

func (ctx *parserContext) TypePredicate(tokens []tok.Token) (expr ast.TypePredicate, remainder []tok.Token, err error) {
	// fmt.Println("TypePredicate", tokens)
	if typeReference, remainder, err := ctx.TypeReference(tokens); err == nil {
		return typeReference, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	if inlineUnion, remainder, err := ctx.InlineUnion(tokens); err == nil {
		return inlineUnion, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	return nil, tokens, ErrNoMatch
}

// relational_comparison_tail = rel_op add_sub_expression .

func (ctx *parserContext) RelationalComparisonTail(left ast.Expression, tokens []tok.Token) (expr ast.Expression, remainder []tok.Token, err error) {
	// fmt.Println("RelationalComparisonTail", tokens)
	operator, remainder, match := ctx.RelOp(tokens)
	if !match {
		return nil, tokens, ErrNoMatch
	}

	right, remainder, err := ctx.AddSubExpression(remainder)
	if err != nil {
		return nil, remainder, err
	}

	return ast.NewRelationalComparison(left, operator, right), remainder, nil
}

func Expression(tokens []tok.Token) (expr ast.Expression, remainder []tok.Token, err error) {
	return (&parserContext{}).Expression(tokens)
}

func TryExpression(tokens []tok.Token) (expr *ast.TryExpression, remainder []tok.Token, err error) {
	return (&parserContext{}).TryExpression(tokens)
}

func BinaryExpression(tokens []tok.Token) (expr ast.Expression, remainder []tok.Token, err error) {
	return (&parserContext{}).BinaryExpression(tokens)
}

func ChainedExpression(tokens []tok.Token) (expr ast.Expression, remainder []tok.Token, err error) {
	return (&parserContext{}).ChainedExpression(tokens)
}

func LogicalOrExpression(tokens []tok.Token) (expr ast.Expression, remainder []tok.Token, err error) {
	return (&parserContext{}).LogicalOrExpression(tokens)
}

func LogicalAndExpression(tokens []tok.Token) (expr ast.Expression, remainder []tok.Token, err error) {
	return (&parserContext{}).LogicalAndExpression(tokens)
}

func ComparisonExpression(tokens []tok.Token) (expr ast.Expression, remainder []tok.Token, err error) {
	return (&parserContext{}).ComparisonExpression(tokens)
}

func AddSubExpression(tokens []tok.Token) (expr ast.Expression, remainder []tok.Token, err error) {
	return (&parserContext{}).AddSubExpression(tokens)
}

func MulDivExpression(tokens []tok.Token) (expr ast.Expression, remainder []tok.Token, err error) {
	return (&parserContext{}).MulDivExpression(tokens)
}

func PowExpression(tokens []tok.Token) (expr ast.Expression, remainder []tok.Token, err error) {
	return (&parserContext{}).PowExpression(tokens)
}

func UnaryExpression(tokens []tok.Token) (expr ast.Expression, remainder []tok.Token, err error) {
	return (&parserContext{}).UnaryExpression(tokens)
}

func PrefixedUnaryExpression(tokens []tok.Token) (expr *ast.UnaryExpression, remainder []tok.Token, err error) {
	return (&parserContext{}).PrefixedUnaryExpression(tokens)
}

func NegatableExpression(tokens []tok.Token) (expr ast.Expression, remainder []tok.Token, err error) {
	return (&parserContext{}).NegatableExpression(tokens)
}

func PrimaryExpression(tokens []tok.Token) (expr ast.Expression, remainder []tok.Token, err error) {
	return (&parserContext{}).PrimaryExpression(tokens)
}

func postfixExpression(tokens []tok.Token, base func([]tok.Token) (ast.Expression, []tok.Token, error), allowTypeMemberAccess bool) (expr ast.Expression, remainder []tok.Token, err error) {
	return (&parserContext{}).postfixExpression(tokens, base, allowTypeMemberAccess)
}

func postfixExpressionWithTails(
	tokens []tok.Token,
	base func([]tok.Token) (ast.Expression, []tok.Token, error),
	allowTypeMemberAccess bool,
	nextTail func(ast.Expression, []tok.Token) (ast.Expression, []tok.Token, error),
) (expr ast.Expression, remainder []tok.Token, err error) {
	return (&parserContext{}).postfixExpressionWithTails(tokens, base, allowTypeMemberAccess, nextTail)
}

func continuePostfixExpression(
	expr ast.Expression,
	tokens []tok.Token,
	remainder []tok.Token,
	nextTail func(ast.Expression, []tok.Token) (ast.Expression, []tok.Token, error),
) (ast.Expression, []tok.Token, error) {
	return (&parserContext{}).continuePostfixExpression(expr, tokens, remainder, nextTail)
}

func postfixTail(expr ast.Expression, tokens []tok.Token) (ast.Expression, []tok.Token, error) {
	return (&parserContext{}).postfixTail(expr, tokens)
}

func postfixTailWithoutTupleUpdate(expr ast.Expression, tokens []tok.Token) (ast.Expression, []tok.Token, error) {
	return (&parserContext{}).postfixTailWithoutTupleUpdate(expr, tokens)
}

func callableReceiverTail(expr ast.Expression, tokens []tok.Token) (ast.Expression, []tok.Token, error) {
	return (&parserContext{}).callableReceiverTail(expr, tokens)
}

func matchPostfixTail(expr ast.Expression, tokens []tok.Token, includeFunctionCall bool, includeTupleUpdate bool) (ast.Expression, []tok.Token, error) {
	return (&parserContext{}).matchPostfixTail(expr, tokens, includeFunctionCall, includeTupleUpdate)
}

func postfixBaseExpression(tokens []tok.Token) (expr ast.Expression, remainder []tok.Token, err error) {
	return (&parserContext{}).postfixBaseExpression(tokens)
}

func postfixBaseExpressionWithoutRange(tokens []tok.Token) (expr ast.Expression, remainder []tok.Token, err error) {
	return (&parserContext{}).postfixBaseExpressionWithoutRange(tokens)
}

func postfixBaseExpressionWithRange(tokens []tok.Token, includeRange bool) (expr ast.Expression, remainder []tok.Token, err error) {
	return (&parserContext{}).postfixBaseExpressionWithRange(tokens, includeRange)
}

func negatablePostfixBaseExpression(tokens []tok.Token) (expr ast.Expression, remainder []tok.Token, err error) {
	return (&parserContext{}).negatablePostfixBaseExpression(tokens)
}

func typeMemberAccessExpression(tokens []tok.Token) (expr ast.Expression, remainder []tok.Token, err error) {
	return (&parserContext{}).typeMemberAccessExpression(tokens)
}

func memberAccessTail(object ast.Node, tokens []tok.Token) (expr *ast.MemberAccess, remainder []tok.Token, err error) {
	return (&parserContext{}).memberAccessTail(object, tokens)
}

func fieldSelector(tokens []tok.Token) (member ast.MemberAccessMember, remainder []tok.Token, err error) {
	return (&parserContext{}).fieldSelector(tokens)
}

func indexedAccessTail(object ast.Expression, tokens []tok.Token) (expr *ast.IndexedAccess, remainder []tok.Token, err error) {
	return (&parserContext{}).indexedAccessTail(object, tokens)
}

func safeIndexedAccessTail(object ast.Expression, tokens []tok.Token) (expr *ast.SafeIndexedAccess, remainder []tok.Token, err error) {
	return (&parserContext{}).safeIndexedAccessTail(object, tokens)
}

func parenthesizedExpression(tokens []tok.Token) (expr ast.Expression, remainder []tok.Token, err error) {
	return (&parserContext{}).parenthesizedExpression(tokens)
}

func TypeComparisonTail(left ast.Expression, tokens []tok.Token) (expr ast.Expression, remainder []tok.Token, err error) {
	return (&parserContext{}).TypeComparisonTail(left, tokens)
}

func TypePredicate(tokens []tok.Token) (expr ast.TypePredicate, remainder []tok.Token, err error) {
	return (&parserContext{}).TypePredicate(tokens)
}

func RelationalComparisonTail(left ast.Expression, tokens []tok.Token) (expr ast.Expression, remainder []tok.Token, err error) {
	return (&parserContext{}).RelationalComparisonTail(left, tokens)
}
