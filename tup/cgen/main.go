package cgen

import (
	"fmt"
	"math/big"
	"path/filepath"
	"slices"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/ir"
)

// EmitPrimaryMain emits the first supported complete C program: a zero-argument
// main in the primary module whose final expression is debug(Int-literal).
func EmitPrimaryMain(p ir.IndexedProgram, module *ast.Module) (string, error) {
	if !p.Valid() {
		return "", fmt.Errorf("invalid semantic snapshot")
	}
	for _, diagnostic := range p.Diagnostics {
		if diagnostic.Severity == ir.SeverityError {
			return "", fmt.Errorf("cannot emit: %s", diagnostic.Message)
		}
	}
	if module == nil || !p.PrimaryModule.Valid() {
		return "", fmt.Errorf("CGEN_MAIN_NOT_FOUND: primary module has no main function")
	}
	if _, ok := p.Modules.Find(p.PrimaryModule); !ok {
		return "", fmt.Errorf("CGEN_MAIN_NOT_FOUND: primary module is absent from the semantic snapshot")
	}

	var mainAST *ast.FunctionDeclaration
	for _, item := range module.TopLevelItems {
		var function *ast.FunctionDeclaration
		switch declaration := item.(type) {
		case *ast.FunctionDeclaration:
			function = declaration
		case *ast.ExportFunctionDeclaration:
			function = declaration.Function
		}
		if function != nil && function.LHS != nil && function.LHS.Name != nil && function.LHS.Name.Name == "main" {
			if mainAST != nil {
				return "", unsupported(function, "multiple main declarations are not supported")
			}
			mainAST = function
		}
	}
	if mainAST == nil {
		return "", fmt.Errorf("CGEN_MAIN_NOT_FOUND: primary module %q does not declare main", module.Name)
	}
	if len(module.TopLevelItems) != 1 {
		return "", unsupported(mainAST, "other primary-module declarations are not emitted yet")
	}

	var mainDeclaration *ir.Declaration
	for i := range p.Declarations {
		declaration := &p.Declarations[i]
		if declaration.Scope == ir.ScopeID(p.PrimaryModule) && declaration.Kind == ir.DeclFunction && declaration.Name == "main" {
			if mainDeclaration != nil {
				return "", unsupported(mainAST, "multiple semantic main declarations are not supported")
			}
			mainDeclaration = declaration
		}
	}
	if mainDeclaration == nil {
		return "", unsupported(mainAST, "main was not published as a primary-module function")
	}
	var mainFunction *ir.Function
	for i := range p.Functions {
		if p.Functions[i].Declaration == mainDeclaration.ID {
			mainFunction = &p.Functions[i]
			break
		}
	}
	if mainFunction == nil || len(mainFunction.Parameters) != 0 || mainFunction.Generic || mainFunction.Effect != ir.Effectful {
		return "", unsupported(mainAST, "main must be an effectful, non-generic function with no parameters")
	}
	if mainAST.Type == nil || !mainAST.Type.InferredReturn {
		return "", unsupported(mainAST, "main result must be inferred with _")
	}
	if !nodeOriginMatches(p, mainAST, mainDeclaration.Origin) || !nodeOriginMatches(p, mainAST, mainFunction.Origin) {
		return "", unsupported(mainAST, "main AST does not match the checked semantic function")
	}
	if mainAST.Body == nil || mainAST.Body.Body == nil || len(mainAST.Body.Body.Statements) != 0 {
		return "", unsupported(mainAST, "main must contain only one final debug call")
	}
	callAST, ok := mainAST.Body.Body.Expression.(*ast.FunctionCall)
	if !ok || callAST == nil {
		return "", unsupported(mainAST.Body, "main must end with a direct debug call")
	}
	callee, ok := callAST.Function.(*ast.FunctionIdentifier)
	if !ok || callee == nil || callee.Name != "debug" || callAST.ParameterTypes != nil || callAST.FunctionBlock != nil {
		return "", unsupported(callAST, "only a direct debug(Int-literal) call is supported")
	}
	args := callAST.Arguments
	if args == nil || args.PartialApplication || args.Args == nil || len(args.Args.Args) != 1 ||
		args.LabeledArgs != nil || args.Args.Args[0] == nil || args.Args.Args[0].Spread {
		return "", unsupported(callAST, "debug requires one positional integer literal")
	}
	integerExpression := args.Args.Args[0].Expr
	integerLiteral := integerLiteralNode(integerExpression)
	if integerLiteral == nil {
		return "", unsupported(callAST, "debug accepts only an integer literal")
	}
	if !integerLiteralSourceMatches(callAST, integerLiteral) {
		return "", unsupported(callAST, "integer literal does not match its parsed source span")
	}

	var debugCall *ir.CallExpr
	for i := range p.Calls {
		call := &p.Calls[i]
		if call.Name == "debug" && nodeOriginMatches(p, callAST, call.Origin) {
			if debugCall != nil {
				return "", unsupported(callAST, "main contains multiple recorded debug calls")
			}
			debugCall = call
		}
	}
	if debugCall == nil || len(debugCall.Arguments) != 1 || debugCall.Arguments[0].Literal != ir.LiteralInteger || !debugCall.Arguments[0].LiteralTemplate {
		return "", unsupported(callAST, "debug call did not lower to one integer literal argument")
	}
	argument := debugCall.Arguments[0]
	if !integerLiteralMatchesArgument(callAST, *debugCall, argument, integerLiteral) || argument.LiteralNegated != integerLiteralNegated(integerExpression) {
		return "", unsupported(callAST, "debug argument facts do not match the parsed integer literal")
	}
	// Emit the checked value, not a second interpretation of the AST spelling.
	value := new(big.Int).SetBytes(argument.IntegerLiteral.Magnitude)
	if argument.LiteralNegated {
		value.Neg(value)
	}
	if !value.IsInt64() {
		return "", unsupported(integerLiteral, "integer literal does not fit Int (internal.I64)")
	}
	if !originContains(mainFunction.Origin, debugCall.Origin) {
		return "", unsupported(callAST, "debug call is not contained in the checked main function")
	}
	intTypes := p.FindTypeCandidates(debugCall.Scope, "Int")
	if len(intTypes) != 1 {
		return "", unsupported(callAST, "the visible prolog must provide one Int type")
	}
	if p.IntrinsicStorage(intTypes[0]) != ir.StorageI64 {
		return "", unsupported(callAST, "the visible Int type must use internal.I64")
	}
	resolvedCall := *debugCall
	resolvedCall.Arguments = []ir.CallArgument{{Type: intTypes[0]}}
	candidates := p.FindCallCandidates(resolvedCall)
	if len(candidates) != 1 {
		return "", unsupported(callAST, "debug(Int) must resolve to one visible prolog function")
	}
	debugFunction, exists := p.Functions.Find(candidates[0])
	if !exists || len(debugFunction.Parameters) != 1 || debugFunction.Parameters[0].Type != intTypes[0] || debugFunction.Effect != ir.Effectful {
		return "", unsupported(callAST, "the selected debug function must be effectful and accept exactly one Int")
	}
	debugDeclaration, exists := p.Declarations.Find(debugFunction.Declaration)
	if !exists || !debugDeclaration.Exported || !slices.Contains(p.Prolog.Modules, ir.ModuleID(debugDeclaration.Scope)) {
		return "", unsupported(callAST, "debug must be an exported function from the selected prolog")
	}
	nilTypes := p.FindTypeCandidates(debugCall.Scope, "Nil")
	if len(nilTypes) != 1 || debugFunction.ResultPending || debugFunction.Result != nilTypes[0] {
		return "", unsupported(callAST, "the selected debug function must return Nil")
	}

	return fmt.Sprintf(`#include <inttypes.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>

static void tu_debug_i64(int64_t value) {
    if (printf("%%" PRId64 "\n", value) < 0) exit(EXIT_FAILURE);
}

static void tu_user_main(void) {
    tu_debug_i64(%s);
}

int main(void) {
    tu_user_main();
    return fflush(stdout) == EOF ? EXIT_FAILURE : EXIT_SUCCESS;
}
`, cInteger(value)), nil
}

func nodeOriginMatches(p ir.IndexedProgram, node ast.Node, origin ir.Origin) bool {
	if node == nil || !origin.Primary.Valid() {
		return false
	}
	start, end := node.Pos(), node.End()
	if start.Filename == "" || start.Offset < 0 || end.Offset < 0 {
		return false
	}
	for _, file := range p.SourceFiles {
		if file.ID == origin.Primary.File && sameSourcePath(file.Path, start.Filename) {
			return uint32(start.Offset) == origin.Primary.Start && uint32(end.Offset) == origin.Primary.End
		}
	}
	return false
}

func sameSourcePath(left, right string) bool {
	left, err := filepath.Abs(filepath.Clean(left))
	if err != nil {
		return false
	}
	right, err = filepath.Abs(filepath.Clean(right))
	return err == nil && left == right
}

func originContains(container, contained ir.Origin) bool {
	outer, inner := container.Primary, contained.Primary
	return outer.Valid() && inner.Valid() && outer.File == inner.File && outer.Start <= inner.Start && inner.End <= outer.End
}

func integerLiteralNode(expression ast.Expression) *ast.IntegerLiteral {
	if unary, ok := expression.(*ast.UnaryExpression); ok && unary != nil {
		if unary.Operator != ast.OpNegSign && unary.Operator != ast.OpPosSign {
			return nil
		}
		expression = unary.Expression
	}
	literal, _ := expression.(*ast.IntegerLiteral)
	return literal
}

func integerLiteralNegated(expression ast.Expression) bool {
	unary, ok := expression.(*ast.UnaryExpression)
	return ok && unary != nil && unary.Operator == ast.OpNegSign
}

func integerLiteralSourceMatches(call *ast.FunctionCall, literal *ast.IntegerLiteral) bool {
	if call == nil || call.Source == nil || literal == nil || literal.StartOffset < 0 || literal.Length <= 0 {
		return false
	}
	start := int64(literal.StartOffset)
	end := start + int64(literal.Length)
	if end < start || end > int64(len(call.Source.Contents)) {
		return false
	}
	return string(call.Source.Contents[int(start):int(end)]) == literal.Value
}

func integerLiteralMatchesArgument(call *ast.FunctionCall, semanticCall ir.CallExpr, argument ir.CallArgument, literal *ast.IntegerLiteral) bool {
	template := argument.IntegerLiteral
	if call == nil || call.Source == nil || literal == nil || template == nil || !template.Valid() || !semanticCall.Origin.Valid() {
		return false
	}
	if literal.Source != nil && literal.Source.Filename != "" && !sameSourcePath(call.Source.Filename, literal.Source.Filename) {
		return false
	}
	start := int64(literal.StartOffset)
	end := start + int64(literal.Length)
	if start < 0 || end <= start || end > int64(^uint32(0)) {
		return false
	}
	span := template.Origin.Primary
	return template.Text == literal.Value && template.Base == literal.Base && template.Sign == ir.IntegerLiteralSignPositive && span.File == semanticCall.Origin.Primary.File && span.Start == uint32(start) && span.End == uint32(end) && originContains(semanticCall.Origin, template.Origin)
}

func cInteger(value *big.Int) string {
	if value.Cmp(new(big.Int).Neg(new(big.Int).Lsh(big.NewInt(1), 63))) == 0 {
		return "INT64_MIN"
	}
	if value.Sign() < 0 {
		return "-INT64_C(" + new(big.Int).Neg(value).String() + ")"
	}
	return "INT64_C(" + value.String() + ")"
}

func unsupported(node ast.Node, message string) error {
	if node != nil {
		position := node.Pos()
		if position.Filename != "" {
			return fmt.Errorf("%s:%d:%d: CGEN_UNSUPPORTED: %s", position.Filename, position.Line, position.Column, message)
		}
	}
	return fmt.Errorf("CGEN_UNSUPPORTED: %s", message)
}
