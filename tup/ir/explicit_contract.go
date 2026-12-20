package ir

import (
	"fmt"
	"math/big"
	"slices"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/tok"
)

// This slice resolves a single unqualified contract selector declared in the
// same module. Contracts are not ordinary value types.
func localExplicitBound(lhs *ast.FunctionDeclarationLHS, contracts contractIndex, shadowed func(string) bool) (*localContract, *ast.TypeIdentifier, bool) {
	if lhs.ParameterTypes == nil {
		return nil, nil, false
	}
	for _, selector := range lhs.ParameterTypes.Parameters {
		name := explicitSelectorName(selector)
		if name == nil || shadowed(name.Name) {
			continue
		}
		matches := contracts[name.Name]
		if len(matches) == 0 {
			continue
		}
		if _, direct := selector.(*ast.TypeReference); !direct || len(matches) != 1 || len(lhs.ParameterTypes.Parameters) != 1 {
			return nil, name, true
		}
		return matches[0], name, true
	}
	return nil, nil, false
}

// Recognize the base name even in unsupported constructor forms so the bound
// cannot disappear when the rest of the selector list contains a valid binder.
func explicitSelectorName(node ast.Node) *ast.TypeIdentifier {
	switch selector := node.(type) {
	case *ast.TypeReference:
		if selector != nil && len(selector.Identifiers) == 0 {
			return selector.TypeIdentifier
		}
	case *ast.GenericType:
		return explicitSelectorName(selector.BaseType)
	case *ast.NamedTuple:
		return selector.TypeIdentifier
	case *ast.DynamicArrayType:
		return explicitSelectorName(selector.ElementType)
	case *ast.FixedSizeArrayType:
		return explicitSelectorName(selector.ElementType)
	case *ast.NilableType:
		return explicitSelectorName(selector.InnerType)
	case *ast.FallibleType:
		return explicitSelectorName(selector.InnerType)
	}
	return nil
}

// Lower a single named field. Check a direct projection or a supported
// binary operation over two direct projections of the same open field.
func applyExplicitFieldBound(p IndexedProgram, candidate *pendingFunction, contractScope ScopeID, types TypeTable, files SourceFileTable, contracts contractIndex, addType func(Type) TypeID) *Diagnostic {
	f := &candidate.function
	diagnose := func(code, message string, origin Origin) *Diagnostic {
		return &Diagnostic{Severity: SeverityError, Code: code, Message: message, Origin: origin}
	}
	declaration := candidate.bound
	boundOrigin := parsedFunctionOriginNode(candidate.bound.LHS.Name, files)
	if len(declaration.members) != 1 {
		return diagnose("GENERIC_CONTRACT_BOUND_UNSUPPORTED", "expected one field in the contract", boundOrigin)
	}
	field, ok := declaration.members[0].node.(*ast.ContractField)
	if !ok || field.Name == nil || field.Name.Name == "_" || field.Name.Name == "" {
		return diagnose("GENERIC_CONTRACT_MEMBER_UNSUPPORTED", "expected a named field", boundOrigin)
	}
	origin := parsedFunctionOriginNode(field.Name, files)
	open := field.TypeParameter != nil
	var result TypeID
	var nested *localContract
	if open {
		binder := field.TypeParameter.Identifier
		if binder == nil || binder.Name == "" || binder.Name == "_" {
			return diagnose("GENERIC_CONTRACT_MEMBER_UNSUPPORTED", "expected a named field type parameter", origin)
		}
		if parsedBareName(field.Type) != binder.Name {
			applied, ok := field.Type.(*ast.GenericType)
			if !ok || applied.BaseType == nil || applied.BaseType.TypeIdentifier == nil || len(applied.BaseType.Identifiers) != 0 ||
				applied.TypeArgs == nil || len(applied.TypeArgs.Arguments) != 1 || applied.TypeArgs.Arguments[0] == nil ||
				parsedBareName(applied.TypeArgs.Arguments[0].Type) != binder.Name {
				return diagnose("GENERIC_CONTRACT_MEMBER_UNSUPPORTED", "expected a local contract applied to the field type parameter", origin)
			}
			matches := contracts[applied.BaseType.TypeIdentifier.Name]
			if len(matches) != 1 {
				return diagnose("GENERIC_CONTRACT_BOUND_UNSUPPORTED", "expected one unambiguous local field contract", parsedFunctionOriginNode(applied.BaseType, files))
			}
			nested = matches[0]
		}
	} else {
		ref, ok := field.Type.(*ast.TypeReference)
		if !ok || ref == nil || ref.TypeIdentifier == nil || len(ref.Identifiers) != 0 {
			return diagnose("GENERIC_CONTRACT_MEMBER_UNSUPPORTED", "expected an unqualified concrete field type", origin)
		}
		var diagnostic Diagnostic
		result, ok, diagnostic = p.ResolveTypeNameWithDiagnostic(contractScope, ref.TypeIdentifier.Name, parsedFunctionOriginNode(ref, files))
		if !ok {
			return &diagnostic
		}
	}
	if len(f.Parameters) != 1 || !open && !f.Result.Valid() {
		return diagnose("GENERIC_CONTRACT_BOUND_UNSUPPORTED", "expected one bounded input and a result", f.Origin)
	}
	receiver, ok := types.Find(f.Parameters[0].Type)
	if !ok || receiver.Kind != TypeGenericParameter || receiver.Declaration != f.Declaration {
		return diagnose("GENERIC_CONTRACT_BOUND_UNSUPPORTED", "expected the contract as the input type", f.Origin)
	}
	parsed := candidate.parsed
	if parsed.Type == nil || len(parsed.Type.Parameters) != 1 || parsed.Body == nil || parsed.Body.Body == nil || len(parsed.Body.Body.Statements) != 0 {
		return diagnose("GENERIC_CONTRACT_BODY_UNSUPPORTED", "cannot check this body against the explicit contract yet", f.Origin)
	}
	parameter, ok := parsed.Type.Parameters[0].(*ast.LabeledParameter)
	if !ok || parameter.Identifier == nil || parameter.Identifier.Name == "_" || parameter.Identifier.Name == "" {
		return diagnose("GENERIC_CONTRACT_BODY_UNSUPPORTED", "expected a named receiver parameter", f.Origin)
	}
	expression := parsed.Body.Body.Expression
	if returned, ok := expression.(*ast.ReturnExpression); ok {
		expression = returned.Expression
	}
	operands := []ast.Expression{expression}
	operation, binary := lowerParsedAddSub(expression, files)
	if !binary && nested != nil && f.ResultPending {
		operation, binary = parsedFieldBoundCall(expression, parameter.Identifier.Name, files)
	}
	binary = open && binary && f.Origin.Primary.contains(operation.Origin.Primary)
	if binary {
		operands = operation.Arguments[:]
	}
	var access FieldProjectionRequirement
	for i, operand := range operands {
		path := parsedProjectionPath(operand, parameter.Identifier.Name, f.Origin.Primary, files)
		if len(path) == 0 {
			return diagnose("GENERIC_CONTRACT_BODY_UNSUPPORTED", "cannot check this body against the explicit contract yet", f.Origin)
		}
		if path[0].Name != field.Name.Name {
			return diagnose("GENERIC_CONTRACT_UNCOVERED", fmt.Sprintf("explicit contract does not cover field %q", path[0].Name), path[0].Origin)
		}
		if len(path) != 1 {
			return diagnose("GENERIC_CONTRACT_BODY_UNSUPPORTED", "cannot check nested projections against this contract yet", path[1].Origin)
		}
		if i == 0 {
			access = path[0]
		}
	}
	if open {
		if !f.ResultPending {
			return diagnose("GENERIC_CONTRACT_RETURN_TYPE_MISMATCH", "an open field cannot guarantee the declared result type; use an inferred result", access.Origin)
		}
		result = addType(Type{Kind: TypeProjectionTerm, Declaration: f.Declaration, Origin: access.Origin})
		if nested != nil {
			operations, diagnostic := p.lowerExplicitOperations(contractScope, nested, result, files)
			if diagnostic != nil {
				return diagnostic
			}
			f.Requirements = operations
		}
		// Name alone cannot distinguish unary and binary requirements or
		// a comparison returning a different type from a self operation.
		covers := func(member OperationRequirement) bool {
			return !member.Fallible && member.Name == operation.Name && member.Result == result && slices.Equal(member.Parameters, []TypeID{result, result})
		}
		if binary && (!slices.ContainsFunc(f.Requirements, covers) ||
			(operation.hasLabels && !matchesContractArgumentNames(nested, operation))) {
			return diagnose("GENERIC_CONTRACT_UNCOVERED", fmt.Sprintf("explicit contract does not cover operation %q", operation.Name), operation.Origin)
		}
		if binary && operation.ufcs {
			for i := range f.Requirements {
				f.Requirements[i].UFCS = covers(f.Requirements[i])
			}
		}
		f.Result, f.ResultPending = result, false
		f.FieldRequirements = []FieldProjectionRequirement{{Receiver: receiver.ID, Name: field.Name.Name, Result: result, Origin: origin}}
		return nil
	}
	// Coverage fixes the field type independently of return compatibility.
	// For a fallible result, check the success type, not the whole union.
	expected := f.Result
	if expected != result {
		if typ, ok := types.Find(expected); ok {
			if typ.Kind != TypeUnion || !typ.ErrorPlaceholder || len(typ.Elements) != 1 {
				return diagnose("GENERIC_CONTRACT_BODY_UNSUPPORTED", "cannot check this return type against the projected field yet", access.Origin)
			}
			expected = typ.Elements[0]
		}
	}
	if result != expected {
		return diagnose("GENERIC_CONTRACT_RETURN_TYPE_MISMATCH", fmt.Sprintf("field %q cannot be returned with the declared result type", access.Name), access.Origin)
	}
	f.FieldRequirements = []FieldProjectionRequirement{{Receiver: receiver.ID, Name: field.Name.Name, Result: result, Origin: origin}}
	return nil
}

// Recognize a direct or UFCS binary call, retaining operand evaluation order.
// The caller checks that both operands are projections of the bounded field.
func parsedFieldBoundCall(expression ast.Expression, formal string, files SourceFileTable) (ParsedOperatorCall, bool) {
	call, ok := expression.(*ast.FunctionCall)
	if !ok || call == nil || call.Source == nil || call.Length <= 0 || call.ParameterTypes != nil || call.FunctionBlock != nil {
		return ParsedOperatorCall{}, false
	}
	name := parsedBareName(call.Function)
	operation := ParsedOperatorCall{}
	firstExplicit := 0
	// The parser represents UFCS as a call on a member-access expression.
	if access, ok := call.Function.(*ast.MemberAccess); ok && access != nil {
		receiver, ok := access.Object.(*ast.MemberAccess)
		if !ok || receiver == nil {
			return ParsedOperatorCall{}, false
		}
		name = parsedBareName(access.Member)
		operation.Arguments[0] = receiver
		operation.ufcs = true
		firstExplicit = 1
	} else if name == formal {
		return ParsedOperatorCall{}, false
	}
	args := call.Arguments
	if name == "" || name == "_" || args == nil || args.PartialApplication {
		return ParsedOperatorCall{}, false
	}
	var positional []*ast.Argument
	var named []*ast.LabeledArgument
	if args.Args != nil {
		positional = args.Args.Args
	}
	if args.LabeledArgs != nil {
		named = args.LabeledArgs.Args
	}
	if firstExplicit+len(positional)+len(named) != len(operation.Arguments) {
		return ParsedOperatorCall{}, false
	}
	operation.Name = name
	for i, arg := range positional {
		if arg == nil || arg.Spread {
			return ParsedOperatorCall{}, false
		}
		operation.Arguments[firstExplicit+i] = arg.Expr
	}
	for i, arg := range named {
		if arg == nil || arg.Argument == nil || arg.Argument.Spread || (arg.Identifier == nil) == (arg.Ordinal == nil) {
			return ParsedOperatorCall{}, false
		}
		slot := firstExplicit + len(positional) + i
		operation.Arguments[slot] = arg.Argument.Expr
		operation.hasLabels = true
		if arg.Identifier != nil {
			if arg.Identifier.Name == "" || arg.Identifier.Name == "_" {
				return ParsedOperatorCall{}, false
			}
			operation.callArguments[slot].Name = arg.Identifier.Name
		} else {
			tokens, tokenErr := tok.Tokenize([]byte(arg.Ordinal.Value), "")
			if tokenErr != nil || len(tokens) != 2 || tokens[0].Value() != arg.Ordinal.Value {
				return ParsedOperatorCall{}, false
			}
			_, rest, parseErr := parse.DecimalLiteral(tokens)
			if parseErr != nil || len(rest) != 1 || rest[0].Type != tok.TokEOF {
				return ParsedOperatorCall{}, false
			}
			_, _, magnitude, valid := integerLiteralFacts(arg.Ordinal.Value)
			value := new(big.Int).SetBytes(magnitude)
			if !valid || !value.IsInt64() || int64(int(value.Int64())) != value.Int64() {
				return ParsedOperatorCall{}, false
			}
			ordinal := int(value.Int64())
			operation.callArguments[slot].Ordinal = &ordinal
		}
	}
	origin := parsedFunctionOriginNode(call, files)
	file, ok := files.Find(origin.Primary.File)
	if !ok || file.Path != call.Source.Filename {
		return ParsedOperatorCall{}, false
	}
	operation.Origin = origin
	return operation, true
}

// Check coverage against the contract's source labels, not the eventual provider's.
func matchesContractArgumentNames(bound *localContract, operation ParsedOperatorCall) bool {
	call := CallExpr{Arguments: operation.callArguments[:]}
	for _, entry := range bound.members {
		member, ok := entry.node.(*ast.ContractFunction)
		if !ok || len(member.Type.Parameters) != 2 {
			continue
		}
		if member.LHS.Name.Name != operation.Name || parsedBareName(member.Type.ReturnType.Type) != entry.binder {
			continue
		}
		if slices.ContainsFunc(member.Type.Parameters, func(param ast.FunctionTypeParameter) bool {
			_, node := parsedFunctionParameter(param)
			return parsedBareName(node) != entry.binder
		}) {
			continue
		}
		var parameters [2]FunctionParameter
		for i, parameter := range member.Type.Parameters {
			parameters[i].Name, _ = parsedFunctionParameter(parameter)
		}
		if matchCallArguments(call, parameters[:], func(CallArgument, FunctionParameter) bool { return true }) {
			return true
		}
	}
	return false
}

// Lower a one-binder contract of pure operations. Unsupported
// members or body shapes must not silently weaken the bound.
func applyExplicitOperationBound(p IndexedProgram, contractScope ScopeID, candidate *pendingFunction, types TypeTable, files SourceFileTable) *Diagnostic {
	f := &candidate.function
	diagnose := func(code, message string, origin Origin) *Diagnostic {
		return &Diagnostic{Severity: SeverityError, Code: code, Message: message, Origin: origin}
	}
	binder := candidate.parsed.LHS.BoundedTypeParameter
	if len(mixedBoundedSelectors(candidate.parsed.LHS)) != 0 {
		for _, parameter := range candidate.parsed.Type.Parameters {
			switch parameter.(type) {
			case *ast.RestParameter, *ast.LabeledRestParameter:
				return diagnose("GENERIC_CONTRACT_BOUND_UNSUPPORTED", "rest parameters are not supported in this bounded form", f.Origin)
			}
		}
		// A checked concrete result is independent of the operation contract.
		// Instantiate that contract on the actual bounded input, not the result.
		for _, input := range f.Parameters {
			term, ok := types.Find(input.Type)
			if !ok || term.Kind != TypeGenericParameter || term.Declaration != f.Declaration || term.Name != binder.Name.Name {
				continue
			}
			if !returnsMatchingFormal(candidate, types) {
				return diagnose("GENERIC_CONTRACT_BODY_UNSUPPORTED", "expected a pure body directly returning a named formal of the explicit result type", f.Origin)
			}
			declared, diagnostic := p.lowerExplicitOperations(contractScope, candidate.bound, term.ID, files)
			if diagnostic == nil {
				f.Requirements = declared
			}
			return diagnostic
		}
		return diagnose("GENERIC_CONTRACT_BOUND_UNSUPPORTED", "expected an input of the constrained type parameter", f.Origin)
	}
	if binder != nil && slices.ContainsFunc(f.Parameters, func(param FunctionParameter) bool { v, _ := types.Find(param.Type); return v.Application != nil }) {
		expr, _, ok := statementFreeBodyExpression(candidate.parsed)
		_, projection := expr.(*ast.MemberAccess)
		if !ok || !projection {
			return diagnose("GENERIC_CONTRACT_BODY_UNSUPPORTED", "expected a checked tuple projection", f.Origin)
		}
		for _, term := range types {
			if term.Kind != TypeGenericParameter || term.Declaration != f.Declaration || term.Name != binder.Name.Name {
				continue
			}
			declared, diag := p.lowerExplicitOperations(contractScope, candidate.bound, term.ID, files)
			if diag != nil {
				return diag
			}
			for _, required := range f.Requirements {
				if !slices.ContainsFunc(declared, func(r OperationRequirement) bool { return sameTupleOperation(r, required) }) {
					return diagnose("GENERIC_CONTRACT_UNCOVERED", "bound does not cover "+required.Name, f.Origin)
				}
			}
			f.Requirements = declared
			return nil
		}
	}
	// Bind to a declaration-owned term, never an unrelated concrete result.
	term := f.Result
	if binder != nil {
		term = 0
		for _, parameter := range candidate.parsed.Type.Parameters {
			switch parameter.(type) {
			case *ast.RestParameter, *ast.LabeledRestParameter:
				return diagnose("GENERIC_CONTRACT_BOUND_UNSUPPORTED", "rest parameters are not supported in this bounded form", f.Origin)
			}
		}
		for _, input := range f.Parameters {
			v, ok := types.Find(input.Type)
			if elem, pattern := types.arrayBinder(v, *f); pattern {
				v = elem
			}
			if ok && v.Kind == TypeGenericParameter && v.Declaration == f.Declaration && v.Name == binder.Name.Name {
				term = v.ID
				break
			}
		}
		if !term.Valid() {
			// A constructor can constrain a binder used only in the result.
			if result, ok := types.Find(f.Result); ok && result.Kind == TypeGenericParameter && result.Declaration == f.Declaration && result.Name == binder.Name.Name {
				term = result.ID
			}
		}
	} else if len(f.Parameters) != 1 || f.Parameters[0].Type != f.Result {
		return diagnose("GENERIC_CONTRACT_BOUND_UNSUPPORTED", "expected one input matching the result", f.Origin)
	}
	if !term.Valid() || !f.Result.Valid() {
		return diagnose("GENERIC_CONTRACT_BOUND_UNSUPPORTED", "expected a constrained input and explicit result", f.Origin)
	}
	declared, diagnostic := p.lowerExplicitOperations(contractScope, candidate.bound, term, files)
	if diagnostic != nil {
		return diagnostic
	}
	for _, field := range f.FieldRequirements {
		return diagnose("GENERIC_CONTRACT_UNCOVERED", fmt.Sprintf("explicit contract does not cover field %q", field.Name), field.Origin)
	}
	// Check direct construction in the same environment as local initializers.
	// Concrete operators require the complete overload set, not source order.
	if binder != nil && f.Effect == EffectPure && candidate.parsed.Body != nil && candidate.parsed.Body.Body != nil {
		body := candidate.parsed.Body.Body
		guarded := len(body.Statements) > 0
		if !guarded {
			walkParsedCallExpression(body.Expression, func(site parsedCallSite) {
				if call, ok := site.expr.(*ast.FunctionCall); ok && parsedConstructorBinder(call.Function) == binder.Name.Name {
					guarded = true
				}
			})
		}
		if guarded {
			candidate.guardedTerm = term
			f.Requirements = declared
			return nil
		}
	}
	if binder != nil && (len(f.Parameters) > 1 || term != f.Result) {
		if expr, _, ok := statementFreeBodyExpression(candidate.parsed); ok && f.Effect == EffectPure {
			if sw, ok := expr.(*ast.SwitchExpression); ok && sw != nil {
				candidate.integerSwitch = sw
				f.Requirements = declared
				return nil
			}
		}
		if returnsMatchingFormal(candidate, types) {
			f.Requirements = declared
			return nil
		}
		f.Requirements = inferBoundFormalOperation(candidate, term, files)
	}
	if len(f.Requirements) == 0 {
		return diagnose("GENERIC_CONTRACT_BODY_UNSUPPORTED", "cannot check this body against the explicit contract yet", f.Origin)
	}
	for _, needed := range f.Requirements {
		if !slices.ContainsFunc(declared, func(member OperationRequirement) bool {
			return sameTupleOperation(member, needed)
		}) {
			return diagnose("GENERIC_CONTRACT_UNCOVERED", fmt.Sprintf("explicit contract does not cover operation %q", needed.Name), needed.Origin)
		}
	}
	f.Requirements = declared
	return nil
}

func returnsMatchingFormal(candidate *pendingFunction, types TypeTable) bool {
	f := candidate.function
	expr, _, ok := statementFreeBodyExpression(candidate.parsed)
	if !ok || f.Effect != EffectPure {
		return false
	}
	name := parsedBareName(expr)
	index := namedParameterIndex(f.Parameters, name)
	if name == "" || name == "_" || index < 0 {
		return false
	}
	input := f.Parameters[index].Type
	if input == f.Result {
		return true
	}
	// Anonymous array signatures can have distinct IDs for the same shape.
	return IndexedProgram{Types: types}.sameArrayShape(input, f.Result)
}

// A direct operator on named formals must match the complete signature.
// Preserve operand order even when the constrained operand is on the right.
func inferBoundFormalOperation(candidate *pendingFunction, term TypeID, files SourceFileTable) []OperationRequirement {
	f := candidate.function
	expr, _, ok := statementFreeBodyExpression(candidate.parsed)
	if !ok || f.Effect != EffectPure {
		return nil
	}
	var name string
	var left, right ast.Expression
	switch n := expr.(type) {
	case *ast.AddSubExpression:
		call, ok := lowerParsedAddSub(n, files)
		if !ok {
			return nil
		}
		name, left, right = call.Name, n.Left, n.Right
	case *ast.MulDivExpression:
		switch n.Operator {
		case ast.OpMul:
			name = "mul"
		case ast.OpDiv:
			name = "div"
		case ast.OpMod:
			name = "mod"
		}
		left, right = n.Left, n.Right
	case *ast.RelationalComparison:
		name = map[ast.RelOp]string{ast.OpLt: "lt?", ast.OpGt: "gt?", ast.OpGte: "gte?", ast.OpLte: "lte?", ast.OpEq: "eq?"}[n.Operator]
		left, right = n.Left, n.Right
	}
	if name == "" {
		return nil
	}
	origin := parsedFunctionOriginNode(expr, files)
	if !origin.Valid() || !f.Origin.Primary.contains(origin.Primary) {
		return nil
	}
	var params []TypeID
	for _, operand := range []ast.Expression{left, right} {
		key := parsedBareName(operand)
		index := namedParameterIndex(f.Parameters, key)
		if key == "" || index < 0 {
			return nil
		}
		params = append(params, f.Parameters[index].Type)
	}
	if !slices.Contains(params, term) {
		return nil
	}
	return []OperationRequirement{{Name: name, Parameters: params, Result: f.Result, Effect: f.Effect, Origin: origin}}
}

// Instantiate the supported operation signatures with the supplied binder term.
func (p IndexedProgram) lowerExplicitOperations(scope ScopeID, bound *localContract, term TypeID, files SourceFileTable) ([]OperationRequirement, *Diagnostic) {
	diagnose := func(code, message string, origin Origin) ([]OperationRequirement, *Diagnostic) {
		return nil, &Diagnostic{Severity: SeverityError, Code: code, Message: message, Origin: origin}
	}
	parameters := bound.LHS.TypeParameters
	boundOrigin := parsedFunctionOriginNode(bound.LHS.Name, files)
	if parameters == nil || len(parameters.Parameters) != 1 || parameters.Parameters[0] == nil || parameters.Parameters[0].Identifier == nil || len(bound.members) == 0 {
		return diagnose("GENERIC_CONTRACT_BOUND_UNSUPPORTED", "expected one contract binder and at least one operation", boundOrigin)
	}

	var declared []OperationRequirement
	for _, entry := range bound.members {
		name := entry.binder
		member, ok := entry.node.(*ast.ContractFunction)
		if !ok || member == nil || member.LHS == nil || member.LHS.Name == nil || member.Type == nil || member.Type.HasSideEffects || member.Type.ReturnType == nil || len(member.Type.Parameters) < 1 || len(member.Type.Parameters) > 2 {
			return diagnose("GENERIC_CONTRACT_MEMBER_UNSUPPORTED", "expected a pure unary or binary operation", boundOrigin)
		}
		origin := parsedFunctionOriginNode(member.LHS.Name, files)
		if name == "" || name == "_" {
			return diagnose("GENERIC_CONTRACT_MEMBER_UNSUPPORTED", "expected a named contract binder", origin)
		}
		resolve := func(node ast.Node) (TypeID, bool) {
			if parsedBareName(node) == name {
				return term, true
			}
			ref, ok := node.(*ast.TypeReference)
			if !ok {
				return 0, false
			}
			id, diagnostic := p.resolveOverloadSelectorTypeReference(scope, ref, origin)
			return id, diagnostic == nil
		}
		var resultNode ast.Node = member.Type.ReturnType.Type
		union, fallible := resultNode.(*ast.UnionWithError)
		if fallible {
			if union == nil || len(union.Members) != 1 {
				return diagnose("GENERIC_CONTRACT_MEMBER_UNSUPPORTED", "expected a single success type for a fallible operation", origin)
			}
			resultNode = union.Members[0]
		}
		result, ok := resolve(resultNode)
		if !ok {
			return diagnose("GENERIC_CONTRACT_MEMBER_UNSUPPORTED", "expected the binder or a known result type", origin)
		}
		req := OperationRequirement{Name: member.LHS.Name.Name, Fallible: fallible, Result: result, Effect: EffectPure, Origin: origin}
		for _, arg := range member.Type.Parameters {
			switch arg.(type) {
			case *ast.Parameter, *ast.LabeledParameter:
			default:
				return diagnose("GENERIC_CONTRACT_MEMBER_UNSUPPORTED", "expected a fixed parameter", origin)
			}
			_, node := parsedFunctionParameter(arg)
			if literal, ok := p.operationInteger(scope, origin, node); ok {
				req.appendArgument(literal)
				continue
			}
			id, ok := resolve(node)
			if !ok {
				return diagnose("GENERIC_CONTRACT_MEMBER_UNSUPPORTED", "expected the binder or a known parameter type", origin)
			}
			req.appendArgument(CallArgument{Type: id})
		}
		if result != term && !slices.Contains(req.Parameters, term) {
			return diagnose("GENERIC_CONTRACT_MEMBER_UNSUPPORTED", "expected the contract binder in the operation signature", origin)
		}
		if !slices.ContainsFunc(declared, func(op OperationRequirement) bool {
			return op.Name == member.LHS.Name.Name && op.Fallible == fallible && op.Result == result && sameOperationArguments(op, req)
		}) {
			declared = append(declared, req)
		}
	}
	return declared, nil
}
