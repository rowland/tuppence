package ir

import (
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

// Inference cannot resolve concrete helpers before overload publication. Use
// the guarded body traversal for symbolic constructors and their operands;
// never publish partial requirements when another expression is unsupported.
func inferConstructorBody(parsed *ast.FunctionDeclaration, fn Function, types TypeTable, files SourceFileTable) []OperationRequirement {
	if !fn.Generic || fn.Effect != EffectPure || len(fn.GenericParameters) != 1 || !fn.Result.Valid() || parsed.Body == nil || parsed.Body.Body == nil {
		return nil
	}
	term := fn.Result
	for _, param := range fn.Parameters {
		if v, ok := types.Find(param.Type); ok && v.Kind == TypeGenericParameter && v.Declaration == fn.Declaration {
			term = v.ID
			break
		}
	}
	g := guardedBodyChecker{p: &IndexedProgram{Types: types, SourceFiles: files}, fn: fn, term: term, infer: true}
	if g.check(parsed) == nil && slices.ContainsFunc(g.fn.Requirements, func(op OperationRequirement) bool { return op.Name == "new" }) {
		return g.fn.Requirements
	}
	return nil
}

// Infer requirements for a directly returned projection, self-addition,
// self-multiplication, or Numeric abs-style if in a statement-free body.
func inferParsedGenericRequirements(parsed *ast.FunctionDeclaration, function Function, types TypeTable, files SourceFileTable, addType func(Type) TypeID) ([]FieldProjectionRequirement, []OperationRequirement) {
	if !function.Generic || len(function.Parameters) != 1 || parsed.Type == nil || len(parsed.Type.Parameters) != 1 ||
		parsed.Body == nil || parsed.Body.Body == nil || len(parsed.Body.Body.Statements) != 0 {
		return nil, nil
	}
	parameter, ok := parsed.Type.Parameters[0].(*ast.LabeledParameter)
	if !ok || parameter.Identifier == nil || parameter.Identifier.Name == "" || parameter.Identifier.Name == "_" {
		return nil, nil
	}
	receiver := function.Parameters[0].Type
	for _, id := range []TypeID{receiver, function.Result} {
		binder, ok := types.Find(id)
		// A widened result is a return context, not the projected term.
		if !ok || binder.Kind != TypeGenericParameter || binder.Declaration != function.Declaration {
			return nil, nil
		}
	}
	expression := parsed.Body.Body.Expression
	if returned, ok := expression.(*ast.ReturnExpression); ok && returned != nil {
		expression = returned.Expression
	}
	name := parameter.Identifier.Name
	var fields []FieldProjectionRequirement
	var operations []OperationRequirement
	call, ok := LowerParsedAddition(expression, files)
	if product, isProduct := expression.(*ast.MulDivExpression); isProduct && product != nil && product.Operator == ast.OpMul && product.Source != nil && product.Length > 0 {
		origin := parsedFunctionOriginNode(product, files)
		file, found := files.Find(origin.Primary.File)
		if found && file.Path == product.Source.Filename {
			call = ParsedOperatorCall{Name: "mul", Arguments: [2]ast.Expression{product.Left, product.Right}, Origin: origin}
			ok = true
		}
	}
	if absCall, absOK := lowerParsedAbsBody(expression, name, function, files); absOK {
		// Preserve the dividend type: abs subtracts from a zero of type a.
		term := function.Result
		operations = []OperationRequirement{{Name: absCall.Name, Parameters: []TypeID{term, term}, Result: term, Effect: EffectPure, Origin: absCall.Origin}}
	} else if ok {
		if function.Effect != EffectPure || !function.Origin.Primary.contains(call.Origin.Primary) {
			return nil, nil
		}
		if parsedBareName(call.Arguments[0]) == name && parsedBareName(call.Arguments[1]) == name {
			if receiver != function.Result {
				return nil, nil
			}
		} else {
			fields = parsedProjectionPath(call.Arguments[0], name, function.Origin.Primary, files)
			right := parsedProjectionPath(call.Arguments[1], name, function.Origin.Primary, files)
			if len(fields) == 0 || !slices.EqualFunc(fields, right, func(a, b FieldProjectionRequirement) bool { return a.Name == b.Name }) {
				return nil, nil
			}
		}
		term := function.Result
		operations = []OperationRequirement{{Name: call.Name, Parameters: []TypeID{term, term}, Result: term, Effect: EffectPure, Origin: call.Origin}}
	} else {
		fields = parsedProjectionPath(expression, name, function.Origin.Primary, files)
	}
	// Allocate only after validating both operands. The shared path keeps
	// the first access span for each hop and the operation keeps its own span.
	for i := range fields {
		fields[i].Receiver = receiver
		if i == len(fields)-1 {
			fields[i].Result = function.Result
		} else {
			fields[i].Result = addType(Type{Kind: TypeProjectionTerm, Declaration: function.Declaration, Origin: fields[i].Origin})
		}
		receiver = fields[i].Result
	}
	return fields, operations
}

// Collect and validate the entire named path before allocating any terms.
func parsedProjectionPath(node ast.Node, parameter string, owner Span, files SourceFileTable) []FieldProjectionRequirement {
	var fields []FieldProjectionRequirement

	for {
		access, ok := node.(*ast.MemberAccess)
		if !ok || access == nil {
			break
		}
		field, ok := access.Member.(*ast.Identifier)
		if !ok || field == nil || field.Name == "" || field.Name == "_" || access.Source == nil || access.Length <= 0 {
			return nil
		}
		origin := parsedFunctionOriginNode(access, files)
		file, ok := files.Find(origin.Primary.File)
		if !ok || file.Path != access.Source.Filename || !owner.contains(origin.Primary) {
			return nil
		}
		fields = append(fields, FieldProjectionRequirement{Name: field.Name, Origin: origin})
		node = access.Object
	}
	if len(fields) == 0 || parsedBareName(node) != parameter {
		return nil
	}
	slices.Reverse(fields)
	return fields
}

func parsedBareName(node ast.Node) string {
	switch identifier := node.(type) {
	case *ast.FunctionIdentifier: // The parser tries this before a bare Identifier.
		if identifier != nil {
			return identifier.Name
		}
	case *ast.Identifier:
		if identifier != nil {
			return identifier.Name
		}
	}
	return ""
}

// lowerParsedAbsBody recognizes `if x < 0 { 0 - x } else { x }` (and binder/literal
// permutations). Integer literals are admitted so a Numeric abs can use a bare 0
// without requiring neg; monomorphization resolves mixed Int overloads.
func lowerParsedAbsBody(expression ast.Expression, name string, function Function, files SourceFileTable) (ParsedOperatorCall, bool) {
	if function.Effect != EffectPure {
		return ParsedOperatorCall{}, false
	}
	branch, ok := expression.(*ast.IfExpression)
	if !ok || branch == nil || !branch.HasElse || len(branch.Conditions) != 1 || len(branch.Blocks) != 2 {
		return ParsedOperatorCall{}, false
	}
	cond, ok := branch.Conditions[0].(ast.Expression)
	if !ok {
		return ParsedOperatorCall{}, false
	}
	rel, ok := cond.(*ast.RelationalComparison)
	if !ok || rel == nil || rel.Operator != ast.OpLt || !absOperand(rel.Left, name) || !absOperand(rel.Right, name) {
		return ParsedOperatorCall{}, false
	}
	if parsedBareName(rel.Left) != name && parsedBareName(rel.Right) != name {
		return ParsedOperatorCall{}, false
	}
	thenExpr, ok := blockResultExpression(branch.Blocks[0])
	if !ok {
		return ParsedOperatorCall{}, false
	}
	elseExpr, ok := blockResultExpression(branch.Blocks[1])
	if !ok || parsedBareName(elseExpr) != name {
		return ParsedOperatorCall{}, false
	}
	sub, ok := lowerParsedAddSub(thenExpr, files)
	if !ok || sub.Name != "sub" || !function.Origin.Primary.contains(sub.Origin.Primary) {
		return ParsedOperatorCall{}, false
	}
	if !absOperand(sub.Arguments[0], name) || !absOperand(sub.Arguments[1], name) {
		return ParsedOperatorCall{}, false
	}
	if parsedBareName(sub.Arguments[0]) != name && parsedBareName(sub.Arguments[1]) != name {
		return ParsedOperatorCall{}, false
	}
	return sub, true
}

func blockResultExpression(block *ast.Block) (ast.Expression, bool) {
	if block == nil || block.Body == nil || len(block.Body.Statements) != 0 || block.Body.Expression == nil {
		return nil, false
	}
	expr := block.Body.Expression
	if returned, ok := expr.(*ast.ReturnExpression); ok && returned != nil {
		expr = returned.Expression
	}
	return expr, expr != nil
}

func absOperand(expr ast.Expression, name string) bool {
	if parsedBareName(expr) == name {
		return true
	}
	lit, ok := expr.(*ast.IntegerLiteral)
	return ok && lit != nil && !lit.Overflow
}
