package ir

import (
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

// ArrayLocal represents one evaluation at the initializer, not at its first
// consumer. An owner and literal source offset identify it through aliases.
type ArrayLocal struct {
	Type TypeID
	Init ArrayInit
}

func (f Function) arrayLocal(offset uint32) *ArrayLocal {
	for i := range f.ArrayLocals {
		a := &f.ArrayLocals[i]
		if a.Init.Origin.Primary.Start == offset {
			return a
		}
	}
	return nil
}

func (p IndexedProgram) sameArrayShape(a, b TypeID) bool {
	x, ok := p.Types.Find(a)
	y, found := p.Types.Find(b)
	return ok && found && x.Kind == TypeArray && y.Kind == TypeArray && x.Element == y.Element && x.FixedLength == y.FixedLength && x.Length == y.Length
}

func (p *IndexedProgram) bindArray(owner FunctionID, id TypeID, init ArrayInit) {
	// Candidate probes share existing rows. Publish only on a private copy.
	p.Functions = slices.Clone(p.Functions)
	for i := range p.Functions {
		fn := &p.Functions[i]
		if fn.ID != owner {
			continue
		}
		j := 0
		for j < len(fn.ArrayLocals) && fn.ArrayLocals[j].Init.Origin.Primary.Start < init.Origin.Primary.Start {
			j++
		}
		fn.ArrayLocals = slices.Insert(slices.Clip(fn.ArrayLocals), j, ArrayLocal{Type: id, Init: init})
		return
	}
}

func (p IndexedProgram) validArrayLocals(fn Function, scope ScopeID) bool {
	var end uint32
	for _, local := range fn.ArrayLocals {
		t, ok := p.Types.Find(local.Type)
		a := local.Init
		span := a.Origin.Primary
		if !ok || fn.Generic || span.Start == 0 || span.Start < end || !fn.Origin.Primary.contains(span) || !p.validArraySource(fn, &a, t, scope) {
			return false
		}
		end = span.End
	}
	if fn.ReturnedArray == 0 {
		return true
	}
	a := fn.arrayLocal(fn.ReturnedArray)
	return a != nil && p.sameArrayShape(a.Type, fn.Result) && !fn.ResultPending && fn.BodyArray == nil && fn.BodyTuple == nil && !fn.BodyReference.Valid() && !fn.BodyCall.Valid() && !fn.BodyConstructor.Valid()
}

// Resolve computed bindings on a disposable snapshot. Only shape IDs escape:
// calls, diagnostics, constructors and initializers are published by the real
// source-order walk. A retry must learn at least one new binding to continue.
type arrayShapes map[uint32]TypeID
type arrayContexts struct {
	shapes    arrayShapes
	conflicts map[Span]bool // All sites in a conflict; true reports it once.
}

func (p IndexedProgram) arrayUseContexts(fn Function, scope ScopeID, body *ast.BlockBody) arrayContexts {
	type use struct {
		call    CallExpr
		node    *ast.FunctionCall
		locals  arrayLocals
		choices arrayChoices
	}
	var pending []use
	locals := arrayLocals{}
	collect := func(site parsedCallSite) {
		node, ok := site.expr.(*ast.FunctionCall)
		if !ok || node.Arguments == nil {
			return
		}
		qualifier, name, ok := parsedCallExpressionHead(node.Function)
		if !ok {
			return
		}
		// Capture the bindings visible here, not later aliases or rebindings.
		visible := arrayLocals{}
		computed := false
		locals.visitArguments(node.Arguments, func(name string, source ast.Expression) bool {
			if name != "" {
				visible[name] = source
				computed = computed || !templateArray(source)
			}
			return false
		})
		if !computed {
			return
		}
		call := CallExpr{Scope: scope, Origin: parsedFunctionOriginNode(node, p.SourceFiles), Qualifier: qualifier, Name: name}
		pending = append(pending, use{call: call, node: node, locals: visible})
	}
	for _, stmt := range body.Statements {
		walkParsedCallSites(stmt, collect)
		locals.observe(stmt, fn)
	}
	walkParsedCallExpression(body.Expression, collect)
	p.Calls = slices.Clip(p.Calls)
	p.Diagnostics = slices.Clip(p.Diagnostics)
	for len(pending) > 0 {
		before := len(fn.ArrayLocals)
		retry := pending[:0]
		for _, u := range pending {
			n := len(p.Diagnostics)
			u.choices = arrayChoices{site: u.call.Origin.Primary}
			_, ambiguous := p.tryArrayCall(u.call, u.node, fn.ID, u.locals, nil, &u.choices)
			if ambiguous {
				retry = append(retry, u)
			}
			p.Diagnostics = p.Diagnostics[:n]
		}
		fn, _ = p.Functions.Find(fn.ID)
		pending = retry
		if len(fn.ArrayLocals) == before {
			break
		}
	}
	types := arrayShapes{}
	// A zero entry means an unresolved use, not absence of context. Do not
	// default an inferred return to a dynamic array to break such a tie.
	var choices []arrayChoices
	for _, u := range pending {
		choices = append(choices, u.choices)
		for key := range u.choices.rows[0] {
			types[key] = 0
		}
	}
	ctx := arrayContexts{shapes: types, conflicts: map[Span]bool{}}
	p.intersectArrayUses(choices, ctx)
	for _, local := range fn.ArrayLocals {
		types[local.Init.Origin.Primary.Start] = local.Type
	}
	return ctx
}

func (p IndexedProgram) arrayUseContext(c *pendingFunction, lit *ast.ArrayLiteral) (TypeID, bool) {
	scope := c.declaration.Scope
	if body, ok := p.functionBodyScope(c.function.ID); ok {
		scope = body
	}
	types := p.arrayUseContexts(c.function, scope, c.parsed.Body.Body)
	id, ok := types.shapes[parsedFunctionOriginNode(lit, p.SourceFiles).Primary.Start]
	return id, ok
}

// The result refers to a checked binding; never rebuild the block at return.
func (p *IndexedProgram) returnGeneratorLocal(fn Function, at Origin) *Diagnostic {
	for i := range p.Functions {
		f := &p.Functions[i]
		if f.ID != fn.ID {
			continue
		}
		local := f.arrayLocal(at.Primary.Start)
		if local == nil || !fn.ResultPending && !p.sameArrayShape(fn.Result, local.Type) {
			break
		}
		if fn.ResultPending {
			f.Result = local.Type
			f.ResultPending = false
		}
		f.ReturnedArray = at.Primary.Start
		return nil
	}
	return &Diagnostic{Severity: SeverityError, Code: "ARRAY_TYPE_MISMATCH", Message: "generated array does not match the result type", Origin: at}
}

// Collect in source order, resolving aliases only after each initializer.
// Calls and the final result have their own contextual checkers. A bare alias
// supplies no context; if its chain ends unused, check the definition here.
func (b arrayBuilder) checkArrayBindings(body *ast.BlockBody, result ast.Expression) (ast.Expression, *Diagnostic) {
	locals := arrayLocals{}
	var definitions []ast.Expression
	consumed := map[*ast.ArrayLiteral]bool{}
	mark := func(_ string, source ast.Expression) bool {
		if lit, ok := source.(*ast.ArrayLiteral); ok {
			consumed[lit] = true
		}
		return false
	}
	visit := func(site parsedCallSite) {
		if node, ok := site.expr.(*ast.FunctionCall); ok && node.Arguments != nil {
			locals.visitArguments(node.Arguments, mark)
		}
	}
	for _, stmt := range body.Statements {
		if len(definitions) > 0 {
			walkParsedCallSites(stmt, visit)
		}
		if source := locals.observe(stmt, b.owner); source != nil {
			definitions = append(definitions, source)
		}
	}
	returned := locals.source(result)
	if len(definitions) == 0 {
		return returned, nil
	}
	walkParsedCallExpression(result, visit)
	mark("", returned)
	for _, source := range definitions {
		if lit, ok := source.(*ast.ArrayLiteral); ok && consumed[lit] && !isGenerator(source) {
			continue
		}
		id, init, d := b.buildSource(source, 0)
		if d != nil {
			return nil, d
		}
		b.p.bindArray(b.owner.ID, id, *init)
	}
	return returned, nil
}
