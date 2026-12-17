package ir

import "github.com/rowland/tuppence/tup/ast"

// Capacity is evaluated once. An empty Body reserves storage without
// populating it. Otherwise evaluate Body once per ordinal, not once per
// append. Fixed arrays take the iteration count directly from their type.
type ArrayGenerator struct {
	Capacity []ArrayStep
	Binder   string
	Body     []ArrayStep
}

// Both generator forms declare their shape independently of consumers.
func (b arrayBuilder) generator(expr ast.Expression, id TypeID) (TypeID, *ArrayInit, *Diagnostic) {
	p, scope := b.p, b.scope
	g := scalarChecker{arrayBuilder: b, fn: b.owner}
	g.integer, _ = p.ResolveTypeName(scope, "Int")
	init := &ArrayInit{Generator: &ArrayGenerator{}}
	plan := init.Generator
	fail := func(code, msg string) *Diagnostic {
		return &Diagnostic{Severity: SeverityError, Code: code, Message: msg, Origin: init.Origin}
	}
	var block *ast.FunctionBlock
	if call, ok := expr.(*ast.ArrayFunctionCall); ok {
		init.Origin = parsedFunctionOriginNode(call, p.SourceFiles)
		block = call.Initializer
		name, ok := call.TypeArg.(*ast.TypeIdentifier)
		if !ok {
			return 0, nil, fail("ARRAY_TYPE_MISMATCH", "expected named element type")
		}
		elem, ok := p.ResolveTypeName(scope, name.Name)
		if !ok {
			return 0, nil, fail("ARRAY_TYPE_MISMATCH", "unknown array element type")
		}
		if !id.Valid() {
			id = b.add(Type{Kind: TypeArray, Element: elem, Origin: init.Origin})
		}
		target, ok := p.Types.Find(id)
		if !ok || target.Kind != TypeArray || target.FixedLength || target.Element != elem {
			return 0, nil, fail("ARRAY_TYPE_MISMATCH", "expected a matching dynamic array result")
		}
		if call.SizeArg != nil {
			expr, ok := call.SizeArg.(ast.Expression)
			if !ok || !g.integer.Valid() || g.compile(expr, init.Origin, &plan.Capacity) != g.integer {
				return 0, nil, fail("ARRAY_CAPACITY_TYPE", "expected an Int capacity")
			}
		}
	} else {
		lit := expr.(*ast.ArrayLiteral)
		init.Origin = parsedFunctionOriginNode(lit, p.SourceFiles)
		block = lit.Initializer
		if !id.Valid() {
			id = g.infer(lit, init)
		}
		target, ok := p.Types.Find(id)
		if !ok || target.Kind != TypeArray || !target.FixedLength || !p.arrayPrefixMatches(scope, lit.ArrayType, target) {
			return 0, nil, fail("ARRAY_TYPE_MISMATCH", "expected a matching fixed array result")
		}
		init.Length = target.Length
	}
	if block != nil {
		g.binder = "it"
		if block.Parameters != nil {
			lhs, ok := block.Parameters.Parameters.(*ast.OrdinalAssignmentLHS)
			if !ok || len(lhs.Identifiers) != 1 || lhs.RestOperator != nil {
				return 0, nil, fail("ARRAY_INITIALIZER_BINDER", "expected one index parameter")
			}
			g.binder = lhs.Identifiers[0].Name
		}
		plan.Binder = g.binder
		t, _ := p.Types.Find(id)
		if block.Body == nil || len(block.Body.Statements) > 0 || g.compile(block.Body.Expression, init.Origin, &plan.Body) != t.Element {
			return 0, nil, fail("ARRAY_INITIALIZER_TYPE", "expected a pure initializer expression of the element type")
		}
	}
	return id, init, nil
}

func (p IndexedProgram) validGenerator(fn Function, a *ArrayInit, t Type, scope ScopeID) bool {
	plan := a.Generator
	if len(a.Elements) != 0 || a.Fill || a.Length != t.Length || t.FixedLength && (len(plan.Capacity) != 0 || len(plan.Body) == 0) {
		return false
	}
	g := scalarChecker{arrayBuilder: arrayBuilder{p: &p, scope: scope, cache: arrayConstructors{}}, fn: fn}
	g.integer, _ = p.ResolveTypeName(scope, "Int")
	if len(plan.Capacity) > 0 && (!g.integer.Valid() || g.validate(plan.Capacity, a.Origin) != g.integer) {
		return false
	}
	if plan.Binder == "" {
		return len(plan.Body) == 0
	}
	g.binder = plan.Binder
	return g.validate(plan.Body, a.Origin) == t.Element
}
