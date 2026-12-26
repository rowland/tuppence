package ir

import (
	"math/big"

	"github.com/rowland/tuppence/tup/ast"
)

func (p IndexedProgram) parsedCallArgumentsFromAST(scope ScopeID, origin Origin, args *ast.FunctionArguments, enclosing FunctionID) (arguments []CallArgument, curry bool, ok bool) {
	return lowerArguments(args, func(expr ast.Expression) (CallArgument, bool) {
		return p.parsedCallArgumentFromExpression(scope, origin, expr, enclosing)
	})
}

func (p IndexedProgram) localTemplateArgument(scope ScopeID, origin Origin, expr ast.Expression, enclosing FunctionID, local localTemplate, index int, uses *[]LocalTemplateUse) (CallArgument, bool) {
	var arg CallArgument
	if local.folded != nil {
		arg = local.folded.cloneFold()
	} else {
		var ok bool
		arg, ok = p.parsedCallArgumentFromExpression(scope, origin, local.literalValue(), enclosing)
		if !ok {
			return CallArgument{}, false
		}
	}
	// A malformed legacy definition can still yield a diagnostic integer
	// call, but never a checked body or a fabricated link.
	def := parsedFunctionOriginNode(local.Name, p.SourceFiles).Primary
	if def.End-def.Start == uint32(len(local.Name.Name)) {
		use := LocalTemplateUse{
			Owner: local.owner, Argument: index, Name: local.Name.Name, Text: local.Initializer.String(), Definition: def,
			Initializer: parsedFunctionOriginNode(local.Initializer, p.SourceFiles).Primary,
			Use:         parsedFunctionOriginNode(expr, p.SourceFiles).Primary,
		}
		if local.folded != nil {
			use.Text = local.folded.FoldedSource
		}
		if use.Name != parsedCallArgumentValueName(expr) {
			return CallArgument{}, false
		}
		arg.localSource = &templateSource{LocalTemplateUse: use}
		if local.alias != nil {
			arg.localSource.alias = local.alias.binding
			arg.localSource.aliasText = local.alias.value.String()
			arg.localSource.aliasOrigin = parsedFunctionOriginNode(local.alias.value, p.SourceFiles).Primary
		}
		if arg.IntegerLiteral != nil {
			arg.localSource.integerToken = arg.IntegerLiteral.Origin.Primary
		}
		*uses = append(*uses, use)
	} else if local.folded != nil {
		return CallArgument{}, false
	}
	return arg, true
}

func lowerArguments(args *ast.FunctionArguments, lower func(ast.Expression) (CallArgument, bool)) (arguments []CallArgument, curry, ok bool) {
	if args == nil {
		return nil, false, true
	}
	if args.PartialApplication {
		curry = true
	}
	if args.Args != nil {
		for _, arg := range args.Args.Args {
			if arg == nil || arg.Spread {
				return nil, false, false
			}
			lowered, argOK := lower(arg.Expr)
			if !argOK {
				return nil, false, false
			}
			arguments = append(arguments, lowered)
		}
	}
	if args.LabeledArgs != nil {
		for _, labeled := range args.LabeledArgs.Args {
			if labeled == nil || labeled.Argument == nil || labeled.Argument.Spread {
				return nil, false, false
			}
			lowered, argOK := lower(labeled.Argument.Expr)
			if !argOK {
				return nil, false, false
			}
			if labeled.Ordinal != nil {
				ord, ordOK := ordinalFromIntegerLiteral(labeled.Ordinal)
				if !ordOK {
					return nil, false, false
				}
				lowered.Ordinal = &ord
			} else if labeled.Identifier != nil {
				lowered.Name = labeled.Identifier.Name
			} else {
				return nil, false, false
			}
			arguments = append(arguments, lowered)
		}
	}
	return arguments, curry, true
}

func booleanArgument(node *ast.BooleanLiteral) (CallArgument, bool) {
	if node == nil || (node.Value != "true" && node.Value != "false") || node.BooleanValue != (node.Value == "true") {
		return CallArgument{}, false
	}
	arg := CallArgument{Literal: LiteralBoolean, LiteralTemplate: true}
	if node.BooleanValue {
		arg.BooleanValue = 1
	}
	return arg, true
}

// parsedCallArgumentFromExpression lowers call-site argument expressions to CallArgument.
//
// The spec restricts formal parameters and tuple member names to identifier, and callable
// names to function_identifier (including ? and !). At a call argument position the parser
// still emits a general expression: the same token can be a value reference, a function
// reference, or part of a larger call, so the grammar stays loose there and we do not
// infer meaning from whether the AST used *ast.Identifier vs *ast.FunctionIdentifier.
// Bare names are normalized to a string and resolved in context (enclosing formals, lexical
// scope, bindings, type names, type predicates). Tighter identifier-only parsing belongs
// only at sites where function_identifier is prohibited, not in this lowering path.
func (p IndexedProgram) parsedCallArgumentFromExpression(scope ScopeID, origin Origin, expr ast.Expression, enclosing FunctionID) (CallArgument, bool) {
	if expr == nil {
		return CallArgument{}, false
	}
	switch node := expr.(type) {
	case *ast.BooleanLiteral:
		return booleanArgument(node)
	case *ast.IntegerLiteral:
		if node == nil {
			return CallArgument{}, false
		}
		start := int64(node.StartOffset)
		end := start + int64(node.Length)
		if !origin.Primary.Valid() || start < 0 || end <= start || end > int64(^uint32(0)) {
			return CallArgument{}, false
		}
		literalOrigin := Origin{Primary: Span{File: origin.Primary.File, Start: uint32(start), End: uint32(end)}}
		return integerArgumentAt(node.Value, literalOrigin)
	case *ast.StringLiteral:
		arg, text, ok := fieldDefaultLiteral(node)
		if !ok {
			return CallArgument{}, false
		}
		at := parsedFunctionOriginNode(node, p.SourceFiles)
		s := at.Primary
		// Only inline literals carry executable data. A local template's
		// initializer is outside the call and has its own provenance.
		if node.Source != nil && s.Valid() && origin.Primary.contains(s) && int(s.End) <= len(node.Source.Contents) && string(node.Source.Contents[s.Start:s.End]) == text {
			arg.StringLiteral = &StringLiteralTemplate{Text: text, Value: node.StringValue, Origin: at}
		}
		return arg, true
	case *ast.FloatLiteral:
		if node == nil {
			return CallArgument{}, false
		}
		return CallArgument{Literal: LiteralFloat, LiteralTemplate: true}, true
	case *ast.UnaryExpression:
		if node == nil || (node.Operator != ast.OpNegSign && node.Operator != ast.OpPosSign) {
			return CallArgument{}, false
		}
		inner, ok := p.parsedCallArgumentFromExpression(scope, origin, node.Expression, enclosing)
		if !ok || inner.Literal != LiteralInteger {
			return CallArgument{}, false
		}
		if node.Operator == ast.OpNegSign {
			inner.LiteralNegated = !inner.LiteralNegated
		}
		return inner, inner.Valid()
	case *ast.Identifier, *ast.FunctionIdentifier:
		name := parsedCallArgumentValueName(expr)
		if name == "" {
			return CallArgument{}, false
		}
		exprOrigin := origin
		if o := parsedFunctionOriginNode(expr, nil); o.Valid() {
			exprOrigin = o
		}
		return p.parsedCallArgumentFromIdentifier(scope, exprOrigin, name, enclosing)
	case *ast.TypeComparison:
		if node == nil || node.Right == nil {
			return CallArgument{}, false
		}
		exprOrigin := origin
		if o := parsedFunctionOriginNode(node, nil); o.Valid() {
			exprOrigin = o
		}
		annotated, ok := p.parsedCallArgumentTypeFromTypePredicate(scope, exprOrigin, node.Right)
		if !ok {
			return CallArgument{}, false
		}
		if node.Left != nil {
			if left, leftOK := p.parsedCallArgumentFromExpression(scope, origin, node.Left, enclosing); leftOK && left.Literal.Valid() {
				return left, left.Valid()
			}
		}
		return CallArgument{Type: annotated}, true
	case *ast.MemberAccess:
		return p.enumArgument(scope, node)
	case *ast.TypeConstructorCall:
		return p.nestedArrayArgument(scope, node)
	case *ast.FunctionCall:
		if arg, ok := p.nestedArrayArgument(scope, node); ok {
			return arg, true
		}
		return p.parsedCallArgumentFromFunctionCall(scope, origin, node, enclosing)
	default:
		return CallArgument{}, false
	}
}

// parsedCallArgumentFromFunctionCall lowers a nested call expression to an argument
// whose type is the callee's resolved result type.
func (p IndexedProgram) parsedCallArgumentFromFunctionCall(scope ScopeID, origin Origin, node *ast.FunctionCall, enclosing FunctionID) (CallArgument, bool) {
	if node == nil {
		return CallArgument{}, false
	}
	if call, diag, handled := p.contextualBracketCall(scope, origin, node, enclosing); handled {
		if diag != nil || call.Indexed == nil || call.Curry {
			return CallArgument{}, false
		}
		return CallArgument{Type: call.Indexed.Result}, true
	}
	qualifier, name, headOK := parsedCallExpressionHead(node.Function)
	if !headOK {
		return CallArgument{}, false
	}
	exprOrigin := origin
	if o := parsedFunctionOriginNode(node, p.SourceFiles); o.Valid() {
		exprOrigin = o
	}
	// A callable argument may depend on its expected signature. Reuse the
	// checked child instead of trying to resolve its bare references again.
	if a, ok := p.nestedArrayArgument(scope, node); ok && a.FromCall.Valid() {
		return a, true
	}
	if qualifier == "" {
		if _, ok := p.parameterCallee(enclosing, name); ok {
			return CallArgument{}, false
		}
	}
	arguments, curry, argsOK := p.parsedCallArgumentsFromAST(scope, exprOrigin, node.Arguments, enclosing)
	if !argsOK || curry {
		return CallArgument{}, false
	}
	call := CallExpr{
		Scope: scope, Qualifier: qualifier, Name: name, Arguments: arguments, Origin: exprOrigin,
	}
	if diagnostic := applyASTCallSiteSelectors(p, scope, node, p.SourceFiles, &call); diagnostic != nil {
		return CallArgument{}, false
	}
	result := p.FindCallCandidatesWithResolution(call)
	if result.OverloadAmbiguity != nil {
		return CallArgument{}, false
	}
	if len(result.Functions) == 1 {
		fn, found := p.findFunction(result.Functions[0])
		// Checked nested results were handled above. This fallback has no
		// substitution: never export a callee's binder into its caller.
		if !found || fn.Generic && !p.validTypeForGenericOwner(fn.Result, 0, make(map[TypeID]bool), false) {
			return CallArgument{}, false
		}
		return CallArgument{Type: fn.Result}, true
	}
	if call.Name == "new" && call.Qualifier != "" {
		if owner := p.callConstructorType(call); owner.Valid() {
			return CallArgument{Type: owner}, true
		}
	}
	return CallArgument{}, false
}

func (p IndexedProgram) parsedCallArgumentFromIdentifier(scope ScopeID, origin Origin, name string, enclosing FunctionID) (CallArgument, bool) {
	if typ, ok := p.parameterTypeOfEnclosingFunction(enclosing, name); ok {
		return CallArgument{Type: typ}, true
	}
	if typ, ok := p.parameterTypeAtCallScope(scope, name); ok {
		return CallArgument{Type: typ}, true
	}
	if typ, ok := p.parsedCallArgumentTypeFromTypeName(scope, origin, name); ok {
		return CallArgument{Type: typ}, true
	}
	if typ, ok := p.bindingTypeAtScope(scope, name); ok {
		return CallArgument{Type: typ}, true
	}
	// Empty constructors carry an exact result type, unlike untyped literals.
	if id, ok := p.ResolveValueReference(scope, name); ok {
		if decl, found := p.Declarations.Find(id); found && decl.EmptyConstructor != nil {
			return CallArgument{Type: decl.EmptyConstructor.Result}, true
		}
	}
	return CallArgument{}, false
}

func (p IndexedProgram) parameterTypeOfEnclosingFunction(enclosing FunctionID, name string) (TypeID, bool) {
	if !enclosing.Valid() || name == "" {
		return 0, false
	}
	fn, ok := p.findFunction(enclosing)
	if !ok {
		return 0, false
	}
	index := namedParameterIndex(fn.Parameters, name)
	if index < 0 {
		return 0, false
	}
	typ := fn.Parameters[index].bindingType()
	return typ, typ.Valid()
}

func (p IndexedProgram) parameterTypeAtCallScope(scope ScopeID, name string) (TypeID, bool) {
	seen := make(map[ScopeID]bool)
	for current, ok := p.Scopes.Find(scope); ok; current, ok = p.Scopes.Find(current.Parent) {
		if seen[current.ID] {
			break
		}
		seen[current.ID] = true
		if fn, ok := p.bodyScopeFunction(current); ok {
			if index := namedParameterIndex(fn.Parameters, name); index >= 0 {
				typ := fn.Parameters[index].bindingType()
				return typ, typ.Valid()
			}
		}
	}
	return 0, false
}

func (p IndexedProgram) bindingTypeAtScope(scope ScopeID, name string) (TypeID, bool) {
	seen := make(map[ScopeID]bool)
	for current, ok := p.Scopes.Find(scope); ok; current, ok = p.Scopes.Find(current.Parent) {
		if seen[current.ID] {
			break
		}
		seen[current.ID] = true
		var selected BindingID
		for _, binding := range p.Bindings {
			if binding.Scope != current.ID || binding.Name != name {
				continue
			}
			selected = binding.ID
		}
		if selected.Valid() {
			binding, ok := p.Bindings.Find(selected)
			if !ok || !binding.TypeSlot.Valid() {
				return 0, false
			}
			typ := TypeID(binding.TypeSlot)
			return typ, typ.Valid()
		}
	}
	return 0, false
}

func (p IndexedProgram) parsedCallArgumentTypeFromTypePredicate(scope ScopeID, origin Origin, predicate ast.TypePredicate) (TypeID, bool) {
	if predicate == nil {
		return 0, false
	}
	switch node := predicate.(type) {
	case *ast.TypeReference:
		return p.parsedCallArgumentTypeFromTypeReference(scope, origin, node)
	default:
		return 0, false
	}
}

func (p IndexedProgram) parsedCallArgumentTypeFromTypeReference(scope ScopeID, origin Origin, ref *ast.TypeReference) (TypeID, bool) {
	if ref == nil {
		return 0, false
	}
	typ, diag := p.resolveOverloadSelectorTypeReference(scope, ref, origin)
	if diag != nil {
		return 0, false
	}
	return typ, typ.Valid()
}

func (p IndexedProgram) parsedCallArgumentTypeFromTypeName(scope ScopeID, origin Origin, name string) (TypeID, bool) {
	matches := p.findSelectorTypeCandidates(scope, name)
	selected, ok, _ := resolveTypeCandidates(matches, name, origin)
	if !ok {
		return 0, false
	}
	return selected, selected.Valid()
}

func parsedCallArgumentValueName(expr ast.Expression) string {
	switch node := expr.(type) {
	case *ast.Identifier:
		if node == nil {
			return ""
		}
		return node.Name
	case *ast.FunctionIdentifier:
		if node == nil {
			return ""
		}
		return node.Name
	default:
		return ""
	}
}

func ordinalFromIntegerLiteral(lit *ast.IntegerLiteral) (int, bool) {
	if lit == nil {
		return 0, false
	}
	sign, _, magnitude, ok := integerLiteralFacts(lit.Value)
	if !ok || sign == IntegerLiteralSignNegative {
		return 0, false
	}
	value := new(big.Int).SetBytes(magnitude)
	if !value.IsInt64() {
		return 0, false
	}
	ord64 := value.Int64()
	ord := int(ord64)
	if int64(ord) != ord64 {
		return 0, false
	}
	return ord, true
}
