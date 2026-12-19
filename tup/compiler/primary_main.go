package compiler

import (
	"crypto/sha256"
	"fmt"
	"math/big"
	"path/filepath"
	"slices"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/ir"
	"github.com/rowland/tuppence/tup/source"
	"github.com/rowland/tuppence/tup/tok"
)

// LowerPrimaryMain checks the current entry-point subset and binds the
// selected intrinsic owner to an explicit operation before target emission.
func LowerPrimaryMain(p ir.IndexedProgram, module *ast.Module) (ir.PrimaryMain, error) {
	if err := validateEmission(p); err != nil {
		return ir.PrimaryMain{}, err
	}
	mainAST, body, err := checkedMain(p, module, true)
	if err != nil {
		return ir.PrimaryMain{}, err
	}
	if err := checkMainSource(p, mainAST, body); err != nil {
		return ir.PrimaryMain{}, err
	}
	return lowerMainOperations(mainAST, body)
}

func validateEmission(p ir.IndexedProgram) error {
	if !p.Valid() {
		return fmt.Errorf("invalid semantic snapshot")
	}
	for _, diagnostic := range p.Diagnostics {
		if diagnostic.Severity == ir.SeverityError {
			return fmt.Errorf("cannot emit: %s", diagnostic.Message)
		}
	}
	return nil
}

func checkedMain(p ir.IndexedProgram, module *ast.Module, standalone bool) (*ast.FunctionDeclaration, *ir.CheckedBody, error) {
	if module == nil || !p.PrimaryModule.Valid() {
		return nil, nil, fmt.Errorf("CGEN_MAIN_NOT_FOUND: primary module has no main function")
	}
	if _, ok := p.Modules.Find(p.PrimaryModule); !ok {
		return nil, nil, fmt.Errorf("CGEN_MAIN_NOT_FOUND: primary module is absent from the semantic snapshot")
	}

	var exported bool
	var mainAST *ast.FunctionDeclaration
	for _, item := range module.TopLevelItems {
		var function *ast.FunctionDeclaration
		switch declaration := item.(type) {
		case *ast.FunctionDeclaration:
			function = declaration
		case *ast.ExportFunctionDeclaration:
			if declaration != nil {
				function = declaration.Function
			}
		}
		if function != nil && function.LHS != nil && function.LHS.Name != nil && function.LHS.Name.Name == "main" {
			if mainAST != nil {
				return nil, nil, unsupported(function, "multiple main declarations are not supported")
			}
			mainAST = function
			_, exported = item.(*ast.ExportFunctionDeclaration)
		}
	}
	if mainAST == nil {
		return nil, nil, fmt.Errorf("CGEN_MAIN_NOT_FOUND: primary module %q does not declare main", module.Name)
	}
	if mainAST.Source == nil || mainAST.StartOffset < 0 || mainAST.Length <= 0 ||
		int64(mainAST.StartOffset)+int64(mainAST.Length) > int64(len(mainAST.Source.Contents)) {
		return nil, nil, unsupported(nil, "invalid main source span")
	}
	if standalone && len(module.TopLevelItems) != 1 {
		return nil, nil, unsupported(mainAST, "other primary-module declarations are not emitted yet")
	}

	var mainDeclaration *ir.Declaration
	for i := range p.Declarations {
		declaration := &p.Declarations[i]
		if declaration.Scope == ir.ScopeID(p.PrimaryModule) && declaration.Kind == ir.DeclFunction && declaration.Name == "main" {
			if mainDeclaration != nil {
				return nil, nil, unsupported(mainAST, "multiple semantic main declarations are not supported")
			}
			mainDeclaration = declaration
		}
	}
	if mainDeclaration == nil {
		return nil, nil, unsupported(mainAST, "main was not published as a primary-module function")
	}
	var mainFunction *ir.Function
	for i := range p.Functions {
		if p.Functions[i].Declaration == mainDeclaration.ID {
			mainFunction = &p.Functions[i]
			break
		}
	}
	if mainFunction == nil || len(mainFunction.Parameters) != 0 || mainFunction.Generic || mainFunction.Cast || standalone && mainFunction.Effect != ir.Effectful {
		return nil, nil, unsupported(mainAST, "main must be a non-generic function with no parameters")
	}
	if mainAST.Type == nil || standalone && (!mainAST.Type.InferredReturn || mainAST.Type.ReturnType != nil) {
		return nil, nil, unsupported(mainAST, "main result must be inferred with _")
	}
	// The legacy output-only API still requires inferred fx. The executable
	// path can also return a process status, including from a pure function.
	if !standalone && mainAST.Type.ReturnType != nil && !entryInteger(p, mainFunction.Result) {
		return nil, nil, unsupported(mainAST, "main result must be Int or omitted")
	}
	if exported != mainDeclaration.Exported || mainAST.LHS.ParameterTypes != nil || mainAST.LHS.BoundedTypeParameter != nil ||
		mainAST.Type.HasSideEffects != (mainFunction.Effect == ir.Effectful) || len(mainAST.Type.Parameters) != 0 ||
		!nodeOriginMatches(p, mainAST, mainDeclaration.Origin) || !nodeOriginMatches(p, mainAST, mainFunction.Origin) {
		return nil, nil, unsupported(mainAST, "main AST does not match the checked semantic function")
	}
	body := mainFunction.StraightLine
	if mainAST.Body == nil || mainAST.Body.Body == nil || body == nil {
		return nil, nil, unsupported(mainAST, "main requires a complete checked body")
	}
	if body.Unsupported.Valid() {
		// No plan exists for an out-of-range literal. Follow the failed site's
		// diagnostic link to the original magnitude, including a bound initializer.
		if body.UnsupportedCall.Valid() {
			call, _ := p.Calls.Find(body.UnsupportedCall)
			if len(call.Arguments) == 1 {
				arg := call.Arguments[0]
				if lit := arg.IntegerLiteral; lit != nil && !lit.Applicability().Allows(arg.LiteralNegated, ir.StorageI64) {
					span, owner := lit.Origin.Primary, mainFunction.Origin.Primary
					if span.File == owner.File && span.Start >= owner.Start && span.End <= owner.End {
						return nil, nil, unsupportedAt(mainAST, span, integerRangeError)
					}
				}
			}
		}
		return nil, nil, unsupportedAt(mainAST, body.Unsupported, "unsupported operation or result in main")
	}
	return mainAST, body, nil
}

const integerRangeError = "integer literal does not fit internal.I64"

// The syntax tree supplies diagnostic positions, never values or scheduling.
func lowerMainOperations(main *ast.FunctionDeclaration, body *ir.CheckedBody) (ir.PrimaryMain, error) {
	var entry ir.PrimaryMain
	for _, op := range body.Operations {
		if op.Integer != nil {
			continue
		}
		arg := op.Plan.Arguments[0].Source
		value, ok := signedI64(arg)
		if !ok {
			return ir.PrimaryMain{}, unsupportedAt(main, arg.IntegerLiteral.Origin.Primary, integerRangeError)
		}
		entry.Steps = append(entry.Steps, ir.MainStep{Operation: ir.PrintI64Line, Value: value})
	}
	return entry, nil
}

func signedI64(arg ir.CallArgument) (int64, bool) {
	value := new(big.Int).SetBytes(arg.IntegerLiteral.Magnitude)
	if arg.LiteralNegated {
		value.Neg(value)
	}
	return value.Int64(), value.IsInt64()
}

func isOutputPlan(p ir.IndexedProgram, call ir.CallExpr, plan ir.ResolvedCallPlan) bool {
	scope, ok := p.Scopes.Find(call.Scope)
	if !ok || scope.Module != p.PrimaryModule || len(plan.Arguments) != 1 {
		return false
	}
	arg := plan.Arguments[0]
	if arg.Adaptation != ir.AdaptLiteral || arg.Storage != ir.StorageI64 || !arg.Constructor.Valid() || arg.Source.IntegerLiteral == nil {
		return false
	}
	return isOutputOwner(p, scope.Parent, call.Name, plan.Function)
}

func isOutputOwner(p ir.IndexedProgram, parent ir.ScopeID, name string, id ir.FunctionID) bool {
	fn, ok := p.Functions.Find(id)
	if !ok {
		return false
	}
	for _, alias := range p.ImportAliases {
		if alias.Scope != parent || alias.Source != ir.ImportAliasSourceProlog || alias.LocalName != name {
			continue
		}
		if alias.Declaration != fn.Declaration && !slices.Contains(alias.Overloads, fn.Declaration) {
			return false
		}
		return slices.ContainsFunc(p.Intrinsics, func(body ir.IntrinsicCall) bool {
			return body.Owner == id && body.Signature.IsPrintI64Line()
		})
	}
	return false
}

// Check bytes once, then compare each operation with the corresponding syntax.
// Neither the digest nor the AST can supply a missing operation or plan.
func checkMainSource(p ir.IndexedProgram, main *ast.FunctionDeclaration, body *ir.CheckedBody) error {
	src := main.Source
	start := int64(main.Body.StartOffset)
	end := start + int64(main.Body.Length)
	if sha256.Sum256(src.Contents) != body.EntrySourceSHA256 ||
		!matchesFunctionName(src, main.LHS.Name, "main", main.StartOffset, start) || main.Body.Source != src ||
		end <= start || end != int64(main.StartOffset)+int64(main.Length) ||
		src.Contents[start] != '{' || src.Contents[end-1] != '}' {
		return unsupported(main, "main AST does not match its source")
	}
	block := main.Body.Body
	if len(block.Statements)+1 != body.Result {
		return unsupported(main, "main does not match its checked operations")
	}
	for i, op := range body.Operations {
		var node ast.Node = block.Expression
		if i < len(block.Statements) {
			node = block.Statements[i]
		}
		if op.Integer != nil {
			if !matchesBinding(src, node, op) {
				return unsupportedAt(main, op.Definition, "invalid local integer binding")
			}
			continue
		}
		recorded, _ := p.Calls.Find(op.Call)
		if !matchesOutputCall(src, node, op, recorded) {
			return unsupportedAt(main, op.Origin, "expected a direct output call with one positional integer")
		}
		if !isOutputPlan(p, recorded, op.Plan) {
			return unsupportedAt(main, op.Origin, "expected an exported prolog function backed by internal.print_i64_line")
		}
	}
	return nil
}

func matchesBinding(src *source.Source, node ast.Node, op ir.BodyOperation) bool {
	bind, ok := node.(*ast.Assignment)
	if !ok || bind == nil || bind.Mut {
		return false
	}
	lhs, ok := bind.Left.(*ast.OrdinalAssignmentLHS)
	if !ok || lhs == nil || lhs.RestOperator != nil || len(lhs.Identifiers) != 1 {
		return false
	}
	id := lhs.Identifiers[0]
	return id != nil && id.Name == op.Name && matchesSpan(src, id.BaseNode, op.Definition) &&
		matchesToken(src, id.BaseNode, op.Name) && matchesInteger(src, bind.Right, op.Origin, *op.Integer)
}

func matchesOutputCall(src *source.Source, node ast.Node, op ir.BodyOperation, recorded ir.CallExpr) bool {
	call, ok := node.(*ast.FunctionCall)
	if !ok || call == nil || op.Name != "" || !matchesSpan(src, call.BaseNode, op.Origin) ||
		call.ParameterTypes != nil || call.FunctionBlock != nil || len(op.Uses) != 1 {
		return false
	}
	callee, ok := call.Function.(*ast.FunctionIdentifier)
	if !ok || callee == nil || recorded.Qualifier != "" || len(recorded.SelectorTypes) != 0 ||
		!matchesFunctionName(src, callee, recorded.Name, call.StartOffset, int64(op.Uses[0].Origin.Start)) {
		return false
	}
	args := call.Arguments
	if len(recorded.Arguments) != 1 || recorded.Arguments[0].Name != "" || recorded.Arguments[0].Ordinal != nil ||
		args == nil || args.PartialApplication || args.LabeledArgs != nil || args.Args == nil ||
		len(args.Args.Args) != 1 || args.Args.Args[0] == nil || args.Args.Args[0].Spread {
		return false
	}
	operand := args.Args.Args[0].Expr
	use := op.Uses[0]
	if use.Definition == 0 {
		return matchesInteger(src, operand, use.Origin, op.Plan.Arguments[0].Source)
	}
	switch id := operand.(type) {
	case *ast.FunctionIdentifier:
		return id != nil && id.Name == use.Name && matchesSpan(src, id.BaseNode, use.Origin) && matchesToken(src, id.BaseNode, use.Name)
	case *ast.Identifier:
		return id != nil && id.Name == use.Name && matchesSpan(src, id.BaseNode, use.Origin) && matchesToken(src, id.BaseNode, use.Name)
	default:
		return false
	}
}

func matchesInteger(src *source.Source, expr ast.Expression, span ir.Span, arg ir.CallArgument) bool {
	if arg.FoldedSource != "" {
		return arg.MatchesFold(expr, span, src)
	}
	template := arg.IntegerLiteral
	if template == nil || template.Sign != ir.IntegerLiteralSignPositive {
		return false
	}
	if sign, ok := expr.(*ast.UnaryExpression); ok {
		if sign == nil || !matchesSpan(src, sign.BaseNode, span) {
			return false
		}
		op, token := ast.OpPosSign, byte('+')
		if arg.LiteralNegated {
			op, token = ast.OpNegSign, '-'
		}
		if sign.Operator != op || src.Contents[span.Start] != token || span.Start >= template.Origin.Primary.Start {
			return false
		}
		expr = sign.Expression
	} else if arg.LiteralNegated || span != template.Origin.Primary {
		return false
	}
	lit, ok := expr.(*ast.IntegerLiteral)
	return ok && lit != nil && lit.Value == template.Text && lit.Base == template.Base &&
		matchesSpan(src, lit.BaseNode, template.Origin.Primary) && matchesToken(src, lit.BaseNode, template.Text)
}

// Parsed nodes in one file share a token source. Compare raw offsets before
// calling Pos: a forged negative offset is not a valid source location.
func matchesSpan(src *source.Source, node ast.BaseNode, span ir.Span) bool {
	return node.Source == src && int64(node.StartOffset) == int64(span.Start) &&
		int64(node.Length) == int64(span.End)-int64(span.Start) && span.Start < span.End && int64(span.End) <= int64(len(src.Contents))
}

// Grouping and annotations can precede the identifier. In that case verify
// the token boundary too: identical bytes inside a comment are not a name.
func matchesFunctionName(src *source.Source, id *ast.FunctionIdentifier, name string, start int32, end int64) bool {
	if start < 0 || end > int64(len(src.Contents)) || id.Name != name || id.StartOffset < start ||
		int64(id.StartOffset)+int64(id.Length) > end || !matchesToken(src, id.BaseNode, name) {
		return false
	}
	if id.StartOffset == start {
		return true
	}
	lexer := tok.NewTokenizer(src.Contents[start:end], src.Filename)
	for {
		token := lexer.Next()
		if token.Type == tok.TokEOF || token.Offset >= id.StartOffset-start {
			return (token.Type == tok.TokID || token.Type == tok.TokFuncID) &&
				token.Offset == id.StartOffset-start && token.Length == id.Length
		}
	}
}

func matchesToken(src *source.Source, node ast.BaseNode, text string) bool {
	start, end := int64(node.StartOffset), int64(node.StartOffset)+int64(node.Length)
	return node.Source == src && start >= 0 && end > start && end <= int64(len(src.Contents)) && string(src.Contents[start:end]) == text
}

func nodeOriginMatches(p ir.IndexedProgram, node *ast.FunctionDeclaration, origin ir.Origin) bool {
	if !origin.Primary.Valid() {
		return false
	}
	start := node.Pos()
	if start.Filename == "" {
		return false
	}
	for _, file := range p.SourceFiles {
		if file.ID == origin.Primary.File && sameSourcePath(file.Path, start.Filename) {
			return matchesSpan(node.Source, node.BaseNode, origin.Primary)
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

func unsupportedAt(main *ast.FunctionDeclaration, span ir.Span, message string) error {
	return unsupported(&ast.BaseNode{Source: main.Source, StartOffset: int32(span.Start)}, message)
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
