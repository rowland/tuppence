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

// An inferred result is not a constraint. Before defaulting its literals,
// ask the ordinary call checker for the first concrete use in this block.
// The later call pass owns publication of calls and diagnostics.
func (p IndexedProgram) arrayUseContext(c *pendingFunction, lit *ast.ArrayLiteral) TypeID {
	key := parsedFunctionOriginNode(lit, p.SourceFiles).Primary.Start
	scope := c.declaration.Scope
	if body, ok := p.functionBodyScope(c.function.ID); ok {
		scope = body
	}
	locals := arrayLocals{}
	p.Calls = slices.Clip(p.Calls)
	p.Diagnostics = slices.Clip(p.Diagnostics)
	for _, stmt := range c.parsed.Body.Body.Statements {
		var target TypeID
		walkParsedCallSites(stmt, func(site parsedCallSite) {
			node, ok := site.expr.(*ast.FunctionCall)
			if !ok || target.Valid() || node.Arguments == nil || !locals.hasArgument(node.Arguments) {
				return
			}
			qualifier, name, ok := parsedCallExpressionHead(node.Function)
			if !ok {
				return
			}
			call := CallExpr{Scope: scope, Origin: parsedFunctionOriginNode(node, p.SourceFiles), Qualifier: qualifier, Name: name}
			if !p.recordArrayCall(call, node, c.function.ID, locals) {
				return
			}
			owner, _ := p.Functions.Find(c.function.ID)
			if local := owner.arrayLocal(key); local != nil {
				target = local.Type
			}
		})
		if target.Valid() {
			return target
		}
		locals.observe(stmt, c.function)
	}
	return 0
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
	mark := func(source ast.Expression) bool {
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
	mark(returned)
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
