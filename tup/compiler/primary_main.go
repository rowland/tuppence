package compiler

import (
	"fmt"
	"math/big"
	"path/filepath"
	"slices"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/ir"
)

// LowerPrimaryMain checks the current entry-point subset and binds the
// selected intrinsic owner to an explicit operation before target emission.
func LowerPrimaryMain(p ir.IndexedProgram, module *ast.Module) (ir.PrimaryMain, error) {
	if !p.Valid() {
		return ir.PrimaryMain{}, fmt.Errorf("invalid semantic snapshot")
	}
	for _, diagnostic := range p.Diagnostics {
		if diagnostic.Severity == ir.SeverityError {
			return ir.PrimaryMain{}, fmt.Errorf("cannot emit: %s", diagnostic.Message)
		}
	}
	if module == nil || !p.PrimaryModule.Valid() {
		return ir.PrimaryMain{}, fmt.Errorf("CGEN_MAIN_NOT_FOUND: primary module has no main function")
	}
	if _, ok := p.Modules.Find(p.PrimaryModule); !ok {
		return ir.PrimaryMain{}, fmt.Errorf("CGEN_MAIN_NOT_FOUND: primary module is absent from the semantic snapshot")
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
				return ir.PrimaryMain{}, unsupported(function, "multiple main declarations are not supported")
			}
			mainAST = function
		}
	}
	if mainAST == nil {
		return ir.PrimaryMain{}, fmt.Errorf("CGEN_MAIN_NOT_FOUND: primary module %q does not declare main", module.Name)
	}
	if len(module.TopLevelItems) != 1 {
		return ir.PrimaryMain{}, unsupported(mainAST, "other primary-module declarations are not emitted yet")
	}

	var mainDeclaration *ir.Declaration
	for i := range p.Declarations {
		declaration := &p.Declarations[i]
		if declaration.Scope == ir.ScopeID(p.PrimaryModule) && declaration.Kind == ir.DeclFunction && declaration.Name == "main" {
			if mainDeclaration != nil {
				return ir.PrimaryMain{}, unsupported(mainAST, "multiple semantic main declarations are not supported")
			}
			mainDeclaration = declaration
		}
	}
	if mainDeclaration == nil {
		return ir.PrimaryMain{}, unsupported(mainAST, "main was not published as a primary-module function")
	}
	var mainFunction *ir.Function
	for i := range p.Functions {
		if p.Functions[i].Declaration == mainDeclaration.ID {
			mainFunction = &p.Functions[i]
			break
		}
	}
	if mainFunction == nil || len(mainFunction.Parameters) != 0 || mainFunction.Generic || mainFunction.Effect != ir.Effectful {
		return ir.PrimaryMain{}, unsupported(mainAST, "main must be an effectful, non-generic function with no parameters")
	}
	if mainAST.Type == nil || !mainAST.Type.InferredReturn {
		return ir.PrimaryMain{}, unsupported(mainAST, "main result must be inferred with _")
	}
	if !nodeOriginMatches(p, mainAST, mainDeclaration.Origin) || !nodeOriginMatches(p, mainAST, mainFunction.Origin) {
		return ir.PrimaryMain{}, unsupported(mainAST, "main AST does not match the checked semantic function")
	}
	if mainAST.Body == nil || mainAST.Body.Body == nil {
		return ir.PrimaryMain{}, unsupported(mainAST, "main requires an output call")
	}
	body := mainAST.Body.Body
	// Match statements one-to-one in source order. Missing, duplicated or
	// reordered syntax must not silently change the checked effects.
	var calls []ir.CallExpr
	for _, call := range p.Calls {
		if call.Scope == mainDeclaration.Scope && originContains(mainFunction.Origin, call.Origin) {
			if len(calls) > 0 && calls[len(calls)-1].Origin.Primary.End > call.Origin.Primary.Start {
				return ir.PrimaryMain{}, unsupported(mainAST, "overlapping or out-of-order calls in main")
			}
			calls = append(calls, call)
		}
	}
	bindings := ir.LeadingIntegerLocals(body)
	statements := body.Statements[len(bindings):]
	used := make([]bool, len(bindings))
	var entry ir.PrimaryMain
	for i := 0; i <= len(statements); i++ {
		var node ast.Node = body.Expression
		if i < len(statements) {
			node = statements[i]
		}
		call, ok := node.(*ast.FunctionCall)
		if !ok || call == nil {
			// Assignment itself may have no source span; point to its value.
			if assignment, isAssignment := node.(*ast.Assignment); isAssignment && assignment != nil {
				node = assignment.Right
			}
			if node == nil || ok || node.Pos().Filename == "" {
				node = mainAST
			}
			return ir.PrimaryMain{}, unsupported(node, "main supports only direct output calls")
		}
		if i >= len(calls) {
			return ir.PrimaryMain{}, unsupported(call, "missing checked output call")
		}
		var bound ast.Expression
		container := calls[i].Origin
		for j, binding := range bindings {
			local, initializer := binding.Name, binding.Initializer
			use := ir.IntegerLocalUse(call, local)
			if use == nil {
				continue
			}
			// Only the initializer is outside the call. Require its exact
			// checked span before the first effect, inside this main.
			lit := integerLiteralNode(initializer)
			if lit == nil ||
				call.Source == nil ||
				!sourceNameMatches(call, local, local.Name, mainFunction.Origin) ||
				!sourceNameMatches(call, use, local.Name, container) ||
				local.End().Offset > int(lit.StartOffset) ||
				int64(lit.StartOffset)+int64(lit.Length) > int64(calls[0].Origin.Primary.Start) {
				return ir.PrimaryMain{}, unsupported(call, "invalid local integer binding or use")
			}
			bound, container, used[j] = initializer, mainFunction.Origin, true
			break
		}
		step, err := lowerOutputCall(p, call, calls[i], bound, container)
		if err != nil {
			return ir.PrimaryMain{}, err
		}
		entry.Steps = append(entry.Steps, step)
	}
	for j, binding := range bindings {
		if !used[j] {
			return ir.PrimaryMain{}, unsupported(binding.Name, "unused local integer binding")
		}
	}
	if len(calls) != len(entry.Steps) {
		return ir.PrimaryMain{}, unsupported(mainAST, "unmatched calls in checked main")
	}
	return entry, nil
}

func sourceNameMatches(call *ast.FunctionCall, node ast.Node, name string, owner ir.Origin) bool {
	start, end := node.Pos(), node.End()
	return start.Filename != "" &&
		sameSourcePath(start.Filename, call.Source.Filename) &&
		int64(start.Offset) >= int64(owner.Primary.Start) &&
		end.Offset > start.Offset &&
		int64(end.Offset) <= int64(owner.Primary.End) &&
		int64(end.Offset) <= int64(len(call.Source.Contents)) &&
		string(call.Source.Contents[start.Offset:end.Offset]) == name
}

func lowerOutputCall(p ir.IndexedProgram, callAST *ast.FunctionCall, recorded ir.CallExpr, bound ast.Expression, container ir.Origin) (ir.MainStep, error) {
	callee, ok := callAST.Function.(*ast.FunctionIdentifier)
	if !ok || callee == nil || callee.Name == "" || callAST.ParameterTypes != nil || callAST.FunctionBlock != nil {
		return ir.MainStep{}, unsupported(callAST, "only a direct integer-literal call is supported")
	}
	args := callAST.Arguments
	if args == nil || args.PartialApplication || args.Args == nil || len(args.Args.Args) != 1 ||
		args.LabeledArgs != nil || args.Args.Args[0] == nil || args.Args.Args[0].Spread {
		return ir.MainStep{}, unsupported(callAST, "output requires one positional integer literal")
	}
	integerExpression := args.Args.Args[0].Expr
	if bound != nil {
		integerExpression = bound
	}
	integerLiteral := integerLiteralNode(integerExpression)
	if integerLiteral == nil {
		return ir.MainStep{}, unsupported(callAST, "output accepts only an integer literal")
	}
	if !integerLiteralSourceMatches(callAST, integerLiteral) {
		return ir.MainStep{}, unsupported(callAST, "integer literal does not match its parsed source span")
	}

	if recorded.Name != callee.Name || recorded.Qualifier != "" || !nodeOriginMatches(p, callAST, recorded.Origin) {
		return ir.MainStep{}, unsupported(callAST, "call does not match the checked main sequence")
	}
	if len(recorded.Arguments) != 1 || recorded.Arguments[0].Literal != ir.LiteralInteger || !recorded.Arguments[0].LiteralTemplate {
		return ir.MainStep{}, unsupported(callAST, "call did not lower to one integer literal argument")
	}
	argument := recorded.Arguments[0]
	if !integerLiteralMatchesArgument(callAST, container, argument, integerLiteral) || argument.LiteralNegated != integerLiteralNegated(integerExpression) {
		return ir.MainStep{}, unsupported(callAST, "output argument facts do not match the parsed integer literal")
	}
	// Lower the checked value, not a second interpretation of the AST spelling.
	value := new(big.Int).SetBytes(argument.IntegerLiteral.Magnitude)
	if argument.LiteralNegated {
		value.Neg(value)
	}
	if !value.IsInt64() {
		return ir.MainStep{}, unsupported(integerLiteral, "integer literal does not fit internal.I64")
	}
	if !isOutputCall(p, recorded) {
		return ir.MainStep{}, unsupported(callAST, "expected an exported prolog function backed by internal.print_i64_line")
	}

	return ir.MainStep{Operation: ir.PrintI64Line, Value: value.Int64()}, nil
}

// Resolve the original literal before checking whether the selected function
// implements output. An intrinsic must never influence overload selection.
func isOutputCall(p ir.IndexedProgram, call ir.CallExpr) bool {
	scope, ok := p.Scopes.Find(call.Scope)
	if !ok || scope.Module != p.PrimaryModule {
		return false
	}
	result := p.FindCallCandidatesWithResolution(call)
	if len(result.Functions) != 1 {
		return false
	}
	plan, ok := p.ResolveCallPlan(result.Call, result.Functions[0])
	if !ok || len(plan.Arguments) != 1 {
		return false
	}
	arg := plan.Arguments[0]
	if arg.Adaptation != ir.AdaptLiteral || arg.Storage != ir.StorageI64 || !arg.Constructor.Valid() {
		return false
	}
	fn, ok := p.Functions.Find(plan.Function)
	if !ok {
		return false
	}
	for _, alias := range p.ImportAliases {
		if alias.Scope != scope.Parent || alias.Source != ir.ImportAliasSourceProlog || alias.LocalName != call.Name {
			continue
		}
		if alias.Declaration != fn.Declaration && !slices.Contains(alias.Overloads, fn.Declaration) {
			return false
		}
		return slices.ContainsFunc(p.Intrinsics, func(body ir.IntrinsicCall) bool {
			return body.Owner == plan.Function && body.Signature.IsPrintI64Line()
		})
	}
	return false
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

func integerLiteralMatchesArgument(call *ast.FunctionCall, container ir.Origin, argument ir.CallArgument, literal *ast.IntegerLiteral) bool {
	template := argument.IntegerLiteral
	if call == nil || call.Source == nil || literal == nil || template == nil || !template.Valid() || !container.Valid() {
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
	return template.Text == literal.Value && template.Base == literal.Base && template.Sign == ir.IntegerLiteralSignPositive && span.File == container.Primary.File && span.Start == uint32(start) && span.End == uint32(end) && originContains(container, template.Origin)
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
