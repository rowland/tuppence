package parse

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
)

// assignment = assignment_lhs "=" [ "mut" ] expression .

func (ctx *parserContext) Assignment(tokens []tok.Token) (assignment *ast.Assignment, remainder []tok.Token, err error) {
	// fmt.Println("Assignment", tok.Types(tokens))

	var left ast.AssignmentLHS
	if left, remainder, err = ctx.AssignmentLHS(tokens); err != nil {
		// Parenthesized expressions can resemble a destructuring LHS.
		if err != ErrNoMatch && !ctx.parenthesizedAssignment(tokens) {
			if _, ok := OpenParen(tokens); ok {
				return nil, tokens, ErrNoMatch
			}
		}
		return nil, remainder, err
	}

	var found bool
	if remainder, found = AssignOp(remainder); !found {
		return nil, tokens, ErrNoMatch
	}

	mut := ast.Immutable
	if ctx.peek(remainder).Type == tok.TokKwMut {
		mut = ast.Mutable
		remainder = remainder[1:]
	}

	var right ast.Expression
	if right, remainder, err = ctx.Expression(remainder); err == ErrNoMatch {
		return nil, remainder, ctx.errorExpecting("expression", remainder)
	} else if err != nil {
		return nil, remainder, err
	}

	return ast.NewAssignment(left, mut, right), remainder, nil
}

// Commit to an invalid parenthesized LHS only when followed by assignment.
func (ctx *parserContext) parenthesizedAssignment(tokens []tok.Token) bool {
	rest, ok := OpenParen(tokens)
	if !ok {
		return false
	}
	depth := 1
	for i, token := range rest {
		switch token.Type {
		case tok.TokOpenParen:
			depth++
		case tok.TokCloseParen:
			depth--
			if depth == 0 {
				_, found := AssignOp(rest[i+1:])
				return found
			}
		}
	}
	return false
}

// assignment_lhs = labeled_assignment_lhs
//                | ordinal_assignment_lhs  .

func (ctx *parserContext) AssignmentLHS(tokens []tok.Token) (lhs ast.AssignmentLHS, remainder []tok.Token, err error) {
	var labeledLHS *ast.LabeledAssignmentLHS
	if labeledLHS, remainder, err = ctx.labeledAssignmentLHS(tokens); err == nil {
		return labeledLHS, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	var ordinalLHS *ast.OrdinalAssignmentLHS
	if ordinalLHS, remainder, err = ctx.ordinalAssignmentLHS(tokens); err == nil {
		return ordinalLHS, remainder, nil
	}

	return nil, tokens, ErrNoMatch
}

// ordinal_assignment_lhs = identifier { "," identifier } [ "," rest_operator ] .

func (ctx *parserContext) ordinalAssignmentLHS(tokens []tok.Token) (lhs *ast.OrdinalAssignmentLHS, remainder []tok.Token, err error) {
	var identifiers []*ast.Identifier

	identifier, remainder, err := ctx.Identifier(tokens)
	if identifier == nil || err != nil {
		return nil, remainder, err
	}

	identifiers = append(identifiers, identifier)

	identifier, remainder2, err := ctx.commaIdentifier(remainder)
	for err == nil {
		identifiers = append(identifiers, identifier)
		remainder = remainder2
		identifier, remainder2, err = ctx.commaIdentifier(remainder2)
	}

	restOperator, remainder3, err := ctx.commaRestOperator(remainder)
	if err == nil {
		remainder = remainder3
	}
	if _, _, err := ctx.commaRestOperator(remainder); err == nil {
		return nil, remainder, ctx.errorNotExpecting(remainder)
	}

	return ast.NewOrdinalAssignmentLHS(identifiers, restOperator), remainder, nil
}

func (ctx *parserContext) commaIdentifier(tokens []tok.Token) (ident *ast.Identifier, remainder []tok.Token, err error) {
	if ctx.peek(tokens).Type != tok.TokComma {
		return nil, nil, ctx.errorExpecting(",", tokens)
	}
	remainder = tokens[1:]
	identifier, remainder, err := ctx.Identifier(remainder)
	if identifier == nil || err != nil {
		return nil, nil, err
	}
	return identifier, remainder, nil
}

// "," rest_operator
// rest_operator = "..." [ identifier ] .

func (ctx *parserContext) commaRestOperator(tokens []tok.Token) (op *ast.RestOperator, remainder []tok.Token, err error) {
	var found bool
	if remainder, found = Comma(tokens); !found {
		return nil, tokens, ErrNoMatch
	}

	restOperator, remainder, err := ctx.RestOperator(remainder)
	if restOperator == nil || err != nil {
		return nil, nil, err
	}
	return restOperator, remainder, nil
}

// rest_operator = "..." [ identifier ] .

func (ctx *parserContext) RestOperator(tokens []tok.Token) (op *ast.RestOperator, remainder []tok.Token, err error) {
	var found bool
	if remainder, found = RestOp(tokens); !found {
		return nil, tokens, ErrNoMatch
	}

	// returns nil if no identifier found, but we already matched the "..."
	identifier, remainder, _ := ctx.Identifier(remainder)

	return ast.NewRestOperator(identifier), remainder, nil
}

// labeled_assignment_lhs = "(" ( rename_identifier | rename_type ) { "," ( rename_identifier | rename_type ) } ")" .

func (ctx *parserContext) labeledAssignmentLHS(tokens []tok.Token) (lhs *ast.LabeledAssignmentLHS, remainder []tok.Token, err error) {
	var renames []ast.Rename

	var found bool
	if remainder, found = OpenParen(tokens); !found {
		return nil, tokens, ErrNoMatch
	}

	rename, remainder, err := ctx.Rename(remainder)
	if rename == nil || err != nil {
		return nil, nil, err
	}
	renames = append(renames, rename)

	rename, remainder2, err := ctx.commaRename(remainder)
	for err == nil {
		renames = append(renames, rename)
		remainder = remainder2
		rename, remainder2, err = ctx.commaRename(remainder2)
	}

	if remainder, found = CloseParen(remainder); !found {
		return nil, remainder, ctx.errorExpectingTokenType(tok.TokCloseParen, remainder)
	}

	return ast.NewLabeledAssignmentLHS(renames), remainder, nil
}

// rename_identifier | rename_type

func (ctx *parserContext) Rename(tokens []tok.Token) (ren ast.Rename, remainder []tok.Token, err error) {
	var errors []error

	id, remainder, err := ctx.RenameIdentifier(tokens)
	if err != nil {
		errors = append(errors, err)
	} else if id != nil {
		return id, remainder, nil
	}

	typeId, remainder, err := ctx.RenameType(tokens)
	if err != nil {
		errors = append(errors, err)
	} else if typeId != nil {
		return typeId, remainder, nil
	}

	return nil, nil, ctx.errorExpectingOneOf("rename_identifier or rename_type", tokens, errors)
}

// "," ( rename_identifier | rename_type )

func (ctx *parserContext) commaRename(tokens []tok.Token) (ren ast.Rename, remainder []tok.Token, err error) {
	var found bool
	if remainder, found = Comma(tokens); !found {
		return nil, tokens, ErrNoMatch
	}
	var rename ast.Rename
	rename, remainder, err = ctx.Rename(remainder)
	if err != nil {
		return nil, remainder, err
	}
	return rename, remainder, nil
}

func Assignment(tokens []tok.Token) (assignment *ast.Assignment, remainder []tok.Token, err error) {
	return (&parserContext{}).Assignment(tokens)
}

func parenthesizedAssignment(tokens []tok.Token) bool {
	return (&parserContext{}).parenthesizedAssignment(tokens)
}

func AssignmentLHS(tokens []tok.Token) (lhs ast.AssignmentLHS, remainder []tok.Token, err error) {
	return (&parserContext{}).AssignmentLHS(tokens)
}

func ordinalAssignmentLHS(tokens []tok.Token) (lhs *ast.OrdinalAssignmentLHS, remainder []tok.Token, err error) {
	return (&parserContext{}).ordinalAssignmentLHS(tokens)
}

func commaIdentifier(tokens []tok.Token) (ident *ast.Identifier, remainder []tok.Token, err error) {
	return (&parserContext{}).commaIdentifier(tokens)
}

func commaRestOperator(tokens []tok.Token) (op *ast.RestOperator, remainder []tok.Token, err error) {
	return (&parserContext{}).commaRestOperator(tokens)
}

func RestOperator(tokens []tok.Token) (op *ast.RestOperator, remainder []tok.Token, err error) {
	return (&parserContext{}).RestOperator(tokens)
}

func labeledAssignmentLHS(tokens []tok.Token) (lhs *ast.LabeledAssignmentLHS, remainder []tok.Token, err error) {
	return (&parserContext{}).labeledAssignmentLHS(tokens)
}

func Rename(tokens []tok.Token) (ren ast.Rename, remainder []tok.Token, err error) {
	return (&parserContext{}).Rename(tokens)
}

func commaRename(tokens []tok.Token) (ren ast.Rename, remainder []tok.Token, err error) {
	return (&parserContext{}).commaRename(tokens)
}
