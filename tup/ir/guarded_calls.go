package ir

import (
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

// A value conditional must produce a value on every path. Branch-local
// statements and nonlocal exits require a separate control-flow check.
func (g *guardedBodyChecker) conditional(n *ast.IfExpression) TypeID {
	if !n.HasElse || len(n.Conditions) == 0 || len(n.Blocks) != len(n.Conditions)+1 || !g.boolean.Valid() {
		return 0
	}
	for _, node := range n.Conditions {
		cond, ok := node.(ast.Expression)
		if !ok || g.expression(cond) != g.boolean {
			return 0
		}
	}
	var result TypeID
	for _, block := range n.Blocks {
		if block == nil || block.Body == nil || len(block.Body.Statements) != 0 {
			return 0
		}
		typ := g.expression(block.Body.Expression)
		if !typ.Valid() || result.Valid() && result != typ {
			return 0
		}
		result = typ
	}
	return result
}

// T(value) and T.new(value) select the same unary constructor.
func (g *guardedBodyChecker) construct(expr ast.Expression) TypeID {
	call, args, ok := g.p.concreteCallHead(g.scope, expr)
	if !ok || args == nil || args.Args == nil || len(args.Args.Args) != 1 || args.LabeledArgs != nil || args.PartialApplication || args.Args.Args[0].Spread {
		return 0
	}
	if n, ok := expr.(*ast.FunctionCall); ok && (n.ParameterTypes != nil || n.FunctionBlock != nil) {
		return 0
	}
	arg := g.expression(args.Args.Args[0].Expr)
	if !arg.Valid() {
		return 0
	}
	edge := OpenCall{Name: call.Name, Qualifier: call.Qualifier, Origin: call.Origin, TypeArgument: g.term, Arguments: []TypeID{arg}}
	edge.Callee, edge.Result = g.resolveOpenCall(edge)
	if edge.Result.Valid() {
		g.calls = append(g.calls, edge)
	}
	return edge.Result
}

// Both a(x) and a.new(x) name the binder a, not a free function or UFCS.
func parsedConstructorBinder(head ast.Expression) string {
	qualifier, name, ok := parsedCallExpressionHead(head)
	if ok && qualifier != "" && name == "new" {
		return qualifier
	}
	return parsedBareName(head)
}

// The binder names a type only while no value binding hides it. Keep the
// literal open: a concrete constructor, not Int, will choose its storage.
func (g *guardedBodyChecker) binderConstructor(n *ast.FunctionCall) TypeID {
	args := n.Arguments
	if _, shadowed := g.names[g.binder]; shadowed || n.ParameterTypes != nil || n.FunctionBlock != nil {
		return 0
	}
	if args == nil || args.PartialApplication || args.LabeledArgs != nil || args.Args == nil || len(args.Args.Args) != 1 {
		return 0
	}
	value := args.Args.Args[0]
	if value == nil || value.Spread {
		return 0
	}
	origin := parsedFunctionOriginNode(n, g.p.SourceFiles)
	if !origin.Valid() || !g.fn.Origin.Primary.contains(origin.Primary) {
		return 0
	}
	arg := g.operand(value.Expr)
	if !arg.Valid() {
		return 0
	}
	return g.require(integerConstructorRequirement(g.term, arg, origin))
}

func integerConstructorRequirement(term TypeID, arg CallArgument, origin Origin) OperationRequirement {
	req := OperationRequirement{Name: "new", Result: term, Effect: EffectPure, Origin: origin}
	req.appendArgument(arg)
	return req
}

func (g *guardedBodyChecker) require(needed OperationRequirement) TypeID {
	if slices.ContainsFunc(g.fn.Requirements, func(op OperationRequirement) bool { return sameTupleOperation(op, needed) }) {
		return needed.Result
	}
	if g.infer {
		g.fn.Requirements = append(g.fn.Requirements, needed)
		return needed.Result
	}
	if g.uncovered == nil {
		g.uncovered = &Diagnostic{Severity: SeverityError, Code: "GENERIC_CONTRACT_UNCOVERED",
			Message: `explicit contract does not cover operation "` + needed.Name + `"`, Origin: needed.Origin}
	}
	return 0
}

// Open arguments are deliberately excluded from concrete overload lookup.
// Check the generic helper at the caller's definition site without creating
// a specialization or recording the caller's binder as a concrete type.
func (g *guardedBodyChecker) helperCall(n *ast.FunctionCall) TypeID {
	name := parsedBareName(n.Function)
	access, method := n.Function.(*ast.MemberAccess)
	if method {
		name = parsedBareName(access.Member)
	}
	args := n.Arguments
	if name == "" || g.names[name].Valid() || n.ParameterTypes != nil || n.FunctionBlock != nil || args == nil || args.PartialApplication || args.LabeledArgs != nil {
		return 0
	}
	edge := OpenCall{Name: name, UFCS: method, TypeArgument: g.term, Origin: parsedFunctionOriginNode(n, g.p.SourceFiles)}
	if !edge.Origin.Valid() || !g.fn.Origin.Primary.contains(edge.Origin.Primary) {
		return 0
	}
	if method {
		receiver, ok := access.Object.(ast.Expression)
		if !ok {
			return 0
		}
		typ := g.expression(receiver)
		if typ != g.term {
			edge.arrayReceiver = parsedBareName(receiver)
		}
		edge.Arguments = append(edge.Arguments, typ)
	}
	if args.Args != nil {
		for _, arg := range args.Args.Args {
			if arg == nil || arg.Spread {
				return 0
			}
			typ := g.expression(arg.Expr)
			if !typ.Valid() {
				return 0
			}
			edge.Arguments = append(edge.Arguments, typ)
		}
	}
	edge.Callee, edge.Result = g.resolveOpenCall(edge)
	if !edge.Result.Valid() {
		return 0
	}
	g.calls = append(g.calls, edge)
	return edge.Result
}

func (g *guardedBodyChecker) indexFallback(index *ast.IndexedAccess, rhs ast.Expression) TypeID {
	block, ok := rhs.(*ast.Block)
	if !ok || block.Body == nil || len(block.Body.Statements) != 0 || g.names["index"].Valid() {
		return 0
	}
	ret, ok := block.Body.Expression.(*ast.ReturnExpression)
	if !ok {
		return 0
	}
	collection, key := g.expression(index.Object), g.expression(index.Index)
	edge := OpenCall{Name: "index", IndexFallback: true, TypeArgument: g.term, Arguments: []TypeID{collection, key}, Origin: parsedFunctionOriginNode(index, g.p.SourceFiles)}
	if !collection.Valid() || !edge.Origin.Valid() || !g.fn.Origin.Primary.contains(edge.Origin.Primary) {
		return 0
	}
	edge.Callee, edge.Result = g.resolveOpenCall(edge)
	if !edge.Result.Valid() {
		return 0
	}
	g.calls = append(g.calls, edge)
	if g.expression(ret.Expression) != g.fn.Result {
		return 0
	}
	return edge.Result
}

// OpenCall retains the definition-site target and the enclosing binder until
// specialization. Arguments are positional and already type-checked.
type OpenCall struct {
	Qualifier     string // Nominal constructor owner, resolved in the definition scope.
	IndexFallback bool   // Fallible lexical index with direct return on the false branch.
	Name          string
	UFCS          bool       // Receiver is argument zero.
	shiftOperator bool       // Only source << and >> permit implicit array fallback.
	arrayReceiver string     // Written receiver of a concrete array update.
	Callee        FunctionID // Zero for a built-in array shift or an operation selected at specialization.
	TypeArgument  TypeID
	Arguments     []TypeID
	Result        TypeID
	Origin        Origin
}

// Resolution alone cannot distinguish a direct call from an operator or
// a receiver call when all three select the same declaration.
type openCallSyntax struct {
	at                            Span
	name, qualifier, receiver     string
	operator, ufcs, indexFallback bool
}

func (edge OpenCall) syntax() openCallSyntax {
	return openCallSyntax{edge.Origin.Primary, edge.Name, edge.Qualifier, edge.arrayReceiver, edge.shiftOperator, edge.UFCS, edge.IndexFallback}
}

func (p IndexedProgram) validOpenCall(owner Function, edge OpenCall) bool {
	decl, ok := p.findDeclaration(owner.Declaration)
	term, found := p.findType(edge.TypeArgument)
	if !ok || !found || !owner.Generic || owner.Effect != EffectPure || term.Kind != TypeGenericParameter || term.Declaration != owner.Declaration || !edge.Result.Valid() || !edge.Origin.Valid() || !owner.Origin.Primary.contains(edge.Origin.Primary) {
		return false
	}
	g := guardedBodyChecker{p: &p, fn: owner, scope: decl.Scope, term: term.ID}
	for _, id := range edge.Arguments {
		if !p.validTypeForGenericOwner(id, owner.Declaration, map[TypeID]bool{}, false) {
			return false
		}
	}
	if edge.UFCS && !edge.Callee.Valid() && !slices.ContainsFunc(owner.Requirements, func(op OperationRequirement) bool { return op.UFCS && edge.matchesOperation(op) }) {
		return false
	}
	callee, result := g.resolveOpenCall(edge)
	return callee == edge.Callee && result == edge.Result
}

func (edge OpenCall) matchesOperation(op OperationRequirement) bool {
	return op.Name == edge.Name && slices.Equal(op.Parameters, edge.Arguments)
}

// Resolve lexical index(collection, key) for a fallback expression. The caller
// checks body-local shadowing of index before looking up declarations.
func (p IndexedProgram) resolveConcreteFallibleIndex(scope ScopeID, collection, key TypeID, origin Origin) (FunctionID, TypeID) {
	if !p.concreteProjectionType(collection, make(map[TypeID]bool)) || !p.concreteProjectionType(key, make(map[TypeID]bool)) {
		return 0, 0
	}
	call := CallExpr{Name: "index", Scope: scope, Origin: origin, Arguments: []CallArgument{{Type: collection}, {Type: key}}}
	ids := p.FindCallCandidates(call)
	if len(ids) != 1 {
		return 0, 0
	}
	fn, ok := p.findFunction(ids[0])
	if !ok || fn.Generic || fn.Effect != EffectPure || fn.ResultPending {
		return 0, 0
	}
	union, ok := p.findType(fn.Result)
	if !ok || union.Kind != TypeUnion || !union.ErrorPlaceholder || len(union.Elements) != 1 {
		return 0, 0
	}
	return p.truthyIndexPayload(fn.ID, union.Elements[0])
}

// Errors are false. Require a guaranteed truthy success payload.
func (p IndexedProgram) truthyIndexPayload(callee FunctionID, result TypeID) (FunctionID, TypeID) {
	if plan, ok := p.PlanTruthTest(result); ok && plan.Mode == TruthTrue {
		return callee, result
	}
	return 0, 0
}

func (g *guardedBodyChecker) resolveOpenCall(edge OpenCall) (FunctionID, TypeID) {
	if edge.shiftOperator && (edge.UFCS || edge.Name != "shl" && edge.Name != "shr" || len(edge.Arguments) != 2) ||
		edge.arrayReceiver != "" && (!edge.UFCS || len(edge.Arguments) != 2 || edge.Arguments[0] == g.term) {
		return 0, 0
	}
	if edge.Qualifier != "" && (edge.Name != "new" || edge.UFCS || edge.IndexFallback || len(edge.Arguments) != 1) {
		return 0, 0
	}
	if edge.IndexFallback {
		if edge.UFCS || edge.Name != "index" || len(edge.Arguments) != 2 {
			return 0, 0
		}
		// A converted key is not an operation required of the binder.
		if edge.Arguments[1] != g.term {
			return g.p.resolveConcreteFallibleIndex(g.scope, edge.Arguments[0], edge.Arguments[1], edge.Origin)
		}
		var result TypeID
		for _, op := range g.fn.Requirements {
			if !edge.matchesOperation(op) {
				continue
			}
			if result.Valid() || op.Effect != EffectPure || !op.Fallible {
				return 0, 0
			}
			result = op.Result
		}
		return g.p.truthyIndexPayload(0, result)
	}
	if edge.UFCS && edge.arrayReceiver == "" {
		if len(edge.Arguments) == 0 || edge.Arguments[0] != g.term {
			return 0, 0
		}
		// A matching contract operation needs no concrete provider yet. Never
		// pass its success type to the next call if the result is fallible.
		var result TypeID
		for _, op := range g.fn.Requirements {
			if !edge.matchesOperation(op) {
				continue
			}
			if op.Fallible || op.Effect != EffectPure || result.Valid() {
				return 0, 0
			}
			result = op.Result
		}
		if result.Valid() {
			return 0, result
		}
	}
	call := CallExpr{Name: edge.Name, Scope: g.scope, Origin: edge.Origin}
	for _, id := range edge.Arguments {
		call.Arguments = append(call.Arguments, CallArgument{Type: id})
	}
	if edge.Qualifier != "" {
		if !g.p.concreteProjectionType(edge.Arguments[0], make(map[TypeID]bool)) {
			return 0, 0
		}
		call.Qualifier = edge.Qualifier
		target, ok := g.p.constructorTarget(call)
		if !ok {
			return 0, 0
		}
		ids := g.p.FindCallCandidates(call)
		if len(ids) != 1 {
			return 0, 0
		}
		fn, ok := g.p.findFunction(ids[0])
		if !ok || fn.Effect != EffectPure || fn.Generic || fn.Result != target.ID {
			return 0, 0
		}
		return fn.ID, fn.Result
	}
	// Leave calls involving the enclosing binder to helper matching.
	if len(edge.Arguments) == 2 && edge.Arguments[1] != g.term {
		if a, ok := g.p.findType(edge.Arguments[0]); ok && a.Kind == TypeArray {
			call.Receiver = edge.arrayReceiver
			callee, result, _ := g.p.resolveArrayUpdate(call, a, !edge.shiftOperator)
			return callee, result
		}
	}
	if edge.arrayReceiver != "" {
		return 0, 0
	}
	return g.resolveHelper(call)
}

func (g *guardedBodyChecker) resolveHelper(call CallExpr) (FunctionID, TypeID) {
	var selected Function
	best := int(^uint(0) >> 1)
	for position, distance := range g.p.visibleFunctions(call) {
		f := g.p.functionAt(position)
		if !f.Generic || len(f.GenericParameters) != 1 || distance > best {
			continue
		}
		bindings, matched := g.p.matchGenericCallArguments(call, f)
		if !matched || bindings.ArgumentsDeferred || bindings.TypeArguments[0] != g.term {
			continue
		}
		if distance == best {
			selected = Function{}
			continue
		}
		selected, best = f, distance
	}
	if !selected.ID.Valid() || selected.Effect != EffectPure || selected.ResultPending || len(selected.FieldRequirements) > 0 || len(selected.Requirements) == 0 {
		return 0, 0
	}
	return selected.ID, g.checkedHelperResult(selected)
}

// Compare full signatures, including fallibility and parameter order, after
// substituting the callee's own binder. Never mutate shared requirements.
func (g *guardedBodyChecker) checkedHelperResult(f Function) TypeID {
	substitute := func(id TypeID) TypeID {
		t, ok := g.p.findType(id)
		if !ok {
			return 0
		}
		if t.Kind == TypeGenericParameter && t.Declaration == f.Declaration && t.Name == f.GenericParameters[0] {
			return g.term
		}
		if !g.p.concreteProjectionType(id, make(map[TypeID]bool)) {
			return 0
		}
		return id
	}
	for _, needed := range f.Requirements {
		needed.Parameters = slices.Clone(needed.Parameters)
		for i, id := range needed.Parameters {
			needed.Parameters[i] = substitute(id)
		}
		needed.Result = substitute(needed.Result)
		if !slices.ContainsFunc(g.fn.Requirements, func(have OperationRequirement) bool {
			// A receiver call in the caller changes its provider preference,
			// not the signature promised to a helper such as max_digits.
			have.UFCS = needed.UFCS
			return sameTupleOperation(have, needed)
		}) {
			return 0
		}
	}
	return substitute(f.Result)
}
