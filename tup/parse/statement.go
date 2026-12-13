package parse

import (
	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/tok"
)

// statement = ( type_qualified_function_declaration
// 	           | type_qualified_declaration
// 	           | type_declaration
// 	           | function_declaration
// 	           | compound_assignment
// 	           | assignment
// 	           | expression
// 	           ) .

func (ctx *parserContext) Statement(tokens []tok.Token) (stmt ast.Statement, remainder []tok.Token, err error) {
	// fmt.Println("Statement", tok.Types(tokens))

	var typeQualifiedFunctionDeclaration *ast.TypeQualifiedFunctionDeclaration
	if typeQualifiedFunctionDeclaration, remainder, err = ctx.TypeQualifiedFunctionDeclaration(tokens); err == nil {
		return typeQualifiedFunctionDeclaration, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	var typeQualifiedDeclaration *ast.TypeQualifiedDeclaration
	if typeQualifiedDeclaration, remainder, err = ctx.TypeQualifiedDeclaration(tokens); err == nil {
		return typeQualifiedDeclaration, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	var typeDeclaration *ast.TypeDeclaration
	if typeDeclaration, remainder, err = ctx.TypeDeclaration(tokens); err == nil {
		return typeDeclaration, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	var functionDeclaration *ast.FunctionDeclaration
	if functionDeclaration, remainder, err = ctx.FunctionDeclaration(tokens); err == nil {
		return functionDeclaration, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	var compoundAssignment *ast.CompoundAssignment
	if compoundAssignment, remainder, err = ctx.CompoundAssignment(tokens); err == nil {
		return compoundAssignment, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	var assignment *ast.Assignment
	if assignment, remainder, err = ctx.Assignment(tokens); err == nil {
		return assignment, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	var expression ast.Expression
	if expression, remainder, err = ctx.Expression(tokens); err == nil {
		statement, ok := expression.(ast.Statement)
		if !ok {
			return nil, remainder, ctx.errorExpecting("statement", remainder)
		}
		return statement, remainder, nil
	} else if err != ErrNoMatch {
		return nil, remainder, err
	}

	return nil, tokens, ErrNoMatch
}

// statements = { statement } .

func (ctx *parserContext) Statements(tokens []tok.Token) (stmts []ast.Statement, remainder []tok.Token, err error) {
	// fmt.Println("Statements", tok.Types(tokens))

	remainder = tokens
	var statements []ast.Statement
	for {
		// Pretty-printed blocks put the first statement after `{` on a new line.
		// OpenParen (used by labeled assignment LHS) skips comments only, so
		// leading EOLs must be consumed here before Statement runs.
		remainder = ctx.skipStatmentSeparators(remainder)
		var statement ast.Statement
		if statement, remainder, err = ctx.Statement(remainder); err == ErrNoMatch {
			break
		} else if err != nil {
			return nil, remainder, err
		}
		statements = append(statements, statement)
	}
	return statements, remainder, nil
}

func (ctx *parserContext) skipStatmentSeparators(tokens []tok.Token) []tok.Token {
	return ctx.skip(tokens, tok.TokEOL, tok.TokComment, tok.TokSemiColon)
}

func Statement(tokens []tok.Token) (stmt ast.Statement, remainder []tok.Token, err error) {
	return (&parserContext{}).Statement(tokens)
}

func Statements(tokens []tok.Token) (stmts []ast.Statement, remainder []tok.Token, err error) {
	return (&parserContext{}).Statements(tokens)
}

func skipStatmentSeparators(tokens []tok.Token) []tok.Token {
	return (&parserContext{}).skipStatmentSeparators(tokens)
}
