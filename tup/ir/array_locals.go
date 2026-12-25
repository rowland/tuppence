package ir

import (
	"maps"
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

// ArrayLocal represents one evaluation at the initializer, not at its first
// consumer. An owner and literal source offset identify it through aliases.
type ArrayLocal struct {
	Producer    ExprID // An existing call result instead of an ArrayInit.
	CallSite    Span
	Type        TypeID
	TemplateUse Span // Nonzero only for materialization of an immutable literal at assignment.
	Init        ArrayInit
	MutableRoot uint32 // First initializer in a fixed-type series, or zero.
}

func (a *ArrayLocal) site() Span {
	if a.Producer.Valid() {
		return a.CallSite
	}
	if a.TemplateUse.Valid() {
		return a.TemplateUse
	}
	return a.Init.Origin.Primary
}

func (f Function) arrayLocal(offset uint32) *ArrayLocal {
	for i := range f.ArrayLocals {
		a := &f.ArrayLocals[i]
		if a.site().Start == offset {
			return a
		}
	}
	return nil
}

func (p IndexedProgram) sameArrayShape(a, b TypeID) bool {
	x, ok := p.findType(a)
	y, found := p.findType(b)
	return ok && found && x.Kind == TypeArray && y.Kind == TypeArray &&
		x.FixedLength == y.FixedLength && x.Length == y.Length &&
		p.exactValueType(x.Element, y.Element)
}

func (p *IndexedProgram) bindArray(owner FunctionID, local ArrayLocal) {
	// Candidate probes share existing rows. Publish only on a private copy.
	p.Functions = slices.Clone(p.Functions)
	for i := range p.Functions {
		fn := &p.Functions[i]
		if fn.ID != owner {
			continue
		}
		j := 0
		for j < len(fn.ArrayLocals) && fn.ArrayLocals[j].site().Start < local.site().Start {
			j++
		}
		fn.ArrayLocals = slices.Insert(slices.Clip(fn.ArrayLocals), j, local)
		return
	}
}

func (p IndexedProgram) validArrayLocals(fn Function, scope ScopeID) bool {
	var end uint32
	for _, local := range fn.ArrayLocals {
		t, ok := p.Types.Find(local.Type)
		a := local.Init
		span := local.site()
		if local.TemplateUse != (Span{}) && (!local.TemplateUse.Valid() || local.MutableRoot == 0 || a.Generator != nil || !fn.Origin.Primary.contains(a.Origin.Primary) || a.Origin.Primary.End > span.Start) {
			return false
		}
		if !ok || fn.Generic || span.Start == 0 || span.Start < end || !fn.Origin.Primary.contains(span) {
			return false
		}
		if local.Producer.Valid() {
			if !p.validArrayProducer(fn, local, scope) {
				return false
			}
		} else if local.CallSite != (Span{}) || !p.validArraySource(fn, &a, t, scope) {
			return false
		}
		if key := local.MutableRoot; key != 0 {
			root := fn.arrayRoot(key)
			if key > span.Start || root == nil || !p.sameArrayShape(root.Type, local.Type) {
				return false
			}
		}
		end = span.End
	}
	if !p.validArrayTransfers(fn) {
		return false
	}
	if fn.ArrayReturn != nil {
		return p.validArrayCallReturn(fn, scope, end)
	}
	if fn.ReturnedArray == 0 {
		return true
	}
	a := fn.arrayLocal(fn.ReturnedArray)
	return a != nil && !fn.inGuard(a.site()) && p.sameArrayShape(a.Type, fn.arrayTailType()) && !fn.ResultPending && fn.BodyArray == nil && fn.BodyTuple == nil && !fn.BodyReference.Valid() && !fn.BodyCall.Valid() && !fn.BodyConstructor.Valid()
}

// Resolve computed bindings on a disposable snapshot. Only shape IDs escape:
// calls, diagnostics, constructors and initializers are published by the real
// source-order walk. A retry must learn at least one new binding to continue.
type arrayShapes map[uint32]TypeID
type arrayContexts struct {
	shapes       arrayShapes
	incompatible map[uint32]bool // Captured values with disjoint earlier call constraints.
	conflicts    map[Span]bool   // All sites in a conflict; true reports it once.
}

func (p IndexedProgram) arrayUseContexts(fn Function, scope ScopeID, body *ast.BlockBody) arrayContexts {
	type use struct {
		call    CallExpr
		args    *ast.FunctionArguments
		site    parsedCallSite
		locals  localBindings
		choices arrayChoices
	}
	var pending []use
	locals := localBindings{}
	collect := func(site parsedCallSite) {
		call, args, ok := p.concreteCallHead(scope, site.expr)
		if !ok || args == nil {
			return
		}
		if node, written := site.expr.(*ast.FunctionCall); written && site.namedReceiverSite(node, call.Qualifier) {
			if _, hidden := locals[call.Qualifier]; hidden {
				return
			}
			if i := namedParameterIndex(fn.Parameters, call.Qualifier); i >= 0 {
				typ, _ := p.findType(fn.Parameters[i].bindingType())
				if typ.Kind != TypeArray {
					return
				}
				args = p.normalizeReceiver(&call, node, call.Qualifier, 0, nil)
			}
		}
		if _, hidden := locals[call.Name]; call.Qualifier == "" && (hidden || namedParameterIndex(fn.Parameters, call.Name) >= 0) {
			return
		}
		// A rejected operand cannot constrain any sibling, including one
		// written before it. Receiver normalization makes this slot-neutral.
		if locals.failedCallArgument(args) {
			return
		}
		// Capture the bindings visible here, not later aliases or rebindings.
		visible := localBindings{}
		computed := false
		locals.visitArguments(args, func(name string, source ast.Expression) bool {
			if name != "" {
				visible[name] = locals[name]
				computed = computed || locals[name].root != nil || !templateArray(source)
			}
			return false
		})
		if !computed {
			return
		}
		pending = append(pending, use{call: call, args: args, site: site, locals: visible})
	}
	for _, stmt := range body.Statements {
		walkParsedCallSites(stmt, collect)
		locals.observe(stmt, fn)
		// planWrite excludes parameter overlaps from array value tracking.
		// Mask every read of that parameter after checking the RHS.
		if _, name := singleAssignment(stmt); name != "" && namedParameterIndex(fn.Parameters, name) >= 0 {
			locals[name] = localBinding{failed: true}
		}
	}
	walkParsedCallExpression(body.Expression, collect)
	// Context inference publishes winners only into its private trial.
	if p.index != nil {
		p = p.constructorProbe()
	}
	p.Calls = slices.Clip(p.Calls)
	p.Diagnostics = slices.Clip(p.Diagnostics)
	for len(pending) > 0 {
		before := len(fn.ArrayLocals)
		retry := pending[:0]
		for _, u := range pending {
			n := len(p.Diagnostics)
			u.choices = arrayChoices{site: u.call.Origin.Primary}
			_, ambiguous := p.tryArrayCall(u.call, u.site, fn.ID, u.args, u.locals, nil, &u.choices)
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
	if len(ctx.conflicts) > 0 {
		ctx.incompatible = map[uint32]bool{}
		for _, u := range pending {
			if _, conflict := ctx.conflicts[u.call.Origin.Primary]; conflict {
				for _, binding := range u.locals {
					ctx.incompatible[parsedFunctionOriginNode(binding.source, p.SourceFiles).Primary.Start] = true
				}
			}
		}
	}
	for _, local := range fn.ArrayLocals {
		types[local.site().Start] = local.Type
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
func (p *IndexedProgram) returnBoundArray(fn Function, at Origin) *Diagnostic {
	for i := range p.Functions {
		f := &p.Functions[i]
		if f.ID != fn.ID {
			continue
		}
		local := f.arrayLocal(at.Primary.Start)
		if local == nil || !fn.ResultPending && !p.acceptsArrayExit(fn, local.Type) {
			break
		}
		if fn.ResultPending {
			f.Result = local.Type
			f.ResultPending = false
		}
		if fn.DeclaredArrayUnion {
			f.ArrayTail = local.Type
		}
		f.ReturnedArray = at.Primary.Start
		return nil
	}
	return &Diagnostic{Severity: SeverityError, Code: "ARRAY_TYPE_MISMATCH", Message: "bound array does not match the result type", Origin: at}
}

// Collect in source order, resolving aliases only after each initializer.
// Calls and the final result have their own contextual checkers. A bare alias
// supplies no context; if its chain ends unused, check the definition here.
func (b arrayBuilder) checkArrayBindings(body *ast.BlockBody, result ast.Expression) (ast.Expression, *Diagnostic) {
	locals := localBindings{}
	type definition struct {
		localBinding
		index int
	}
	var definitions []definition
	consumed := map[*ast.ArrayLiteral]bool{}
	mark := func(_ string, source ast.Expression) bool {
		if lit, ok := source.(*ast.ArrayLiteral); ok {
			consumed[lit] = true
		}
		return false
	}
	visit := func(site parsedCallSite) {
		if _, args, ok := b.p.concreteCallHead(b.scope, site.expr); ok && args != nil {
			if node, ordinary := site.expr.(*ast.FunctionCall); !ordinary || !b.genericArrayUse(node) {
				locals.visitArguments(args, mark)
			}
		}
	}
	hidden := map[string]bool{}
	for index, stmt := range body.Statements {
		if path, ret := arrayGuardReturn(stmt); ret != nil {
			// Resolve aliases before deciding which outer initializers are unused.
			// Shadowing alone is not a use; an RHS still sees the previous name.
			outer := locals
			locals = maps.Clone(outer)
			for _, branch := range path {
				for _, statement := range branch.Blocks[0].Body.Statements {
					bind, name := singleAssignment(statement)
					if bind == nil {
						continue
					}
					walkParsedCallExpression(bind.Right, visit)
					locals[name] = localBinding{source: locals.source(bind.Right)}
					hidden[name] = true
				}
			}
			if t, ok := b.p.Types.Find(b.owner.Result); ok && (t.Kind == TypeArray || b.owner.DeclaredArrayUnion) {
				mark("", locals.source(ret.Expression))
				walkParsedCallExpression(ret.Expression, visit)
			}
			locals = outer
		} else if len(definitions) > 0 {
			walkParsedCallSites(stmt, visit)
		}
		def, code := locals.observe(stmt, b.owner)
		if code != "" {
			bind := stmt.(*ast.Assignment)
			at := parsedFunctionOriginNode(bind.Right, b.p.SourceFiles)
			if !b.owner.Origin.Primary.contains(at.Primary) {
				at = b.owner.Origin
			}
			msg := arrayBindingMessage(code)
			return nil, &Diagnostic{Severity: SeverityError, Code: code, Message: msg, Origin: at}
		}
		if def.assignment != nil {
			mark("", def.source)
		}
		if def.source != nil {
			definitions = append(definitions, definition{def, index})
		}
	}
	if name := parsedBareName(result); hidden[name] && namedParameterIndex(b.owner.Parameters, name) < 0 {
		if _, exists := locals[name]; !exists {
			// Only defer a scalar scope error when the lexical return collector
			// owns this body. Array guards still issue their own diagnostics.
			target, _ := b.p.Types.Find(b.owner.Result)
			lexical := !b.owner.Generic && !b.owner.DeclaredArrayUnion && b.p.errorMarker(target) >= 0 && (transferSyntax{b.p, b.scope}).branchExits(body.Statements, result) != nil
			if !lexical {
				d := parsedCallDiagnostic(parsedFunctionOriginNode(result, b.p.SourceFiles), "ARRAY_BLOCK_SCOPE", "array binding is not visible outside its guard")
				return nil, &d
			}
		}
	}
	returned := locals.source(result)
	if len(definitions) == 0 {
		return returned, nil
	}
	walkParsedCallExpression(result, visit)
	mark("", returned)
	for _, def := range definitions {
		source := def.source
		if def.mutable {
			if d := b.bindMutable(def.localBinding, body, def.index); d != nil {
				return nil, d
			}
			continue
		}
		if lit, ok := source.(*ast.ArrayLiteral); ok && consumed[lit] && !isGenerator(source) {
			continue
		}
		id, init, d := b.buildSource(source, 0)
		if d != nil {
			return nil, d
		}
		b.p.bindArray(b.owner.ID, ArrayLocal{Type: id, Init: *init})
	}
	return returned, nil
}

// The first initializer fixes the complete array type, not its dynamic length.
// Each later literal gets that context even when the new value goes unread.
func (b arrayBuilder) bindMutable(def localBinding, body *ast.BlockBody, index int) *Diagnostic {
	root := parsedFunctionOriginNode(def.root, b.p.SourceFiles).Primary.Start
	var target TypeID
	site := def.assignment
	if site == nil {
		site = def.source
	}
	if site != def.root {
		fn, _ := b.p.Functions.Find(b.owner.ID)
		first := fn.arrayRoot(root)
		if first == nil {
			return &Diagnostic{Severity: SeverityError, Code: "ARRAY_LOCAL_CONFLICT", Message: "missing initial array binding", Origin: b.owner.Origin}
		}
		target = first.Type
	}
	if def.assignment != nil {
		return b.transferArray(def, root, target, body, index)
	}
	id, init, d := b.buildSource(def.source, target)
	if d != nil {
		return d
	}
	b.p.bindArray(b.owner.ID, ArrayLocal{Type: id, Init: *init, MutableRoot: root})
	return nil
}
func arrayBindingMessage(code string) string {
	msg := "expected an array initializer or a compatible local array"
	switch code {
	case "ARRAY_TYPE_MISMATCH":
		msg = "cannot assign a scalar to an array binding"
	case "ARRAY_IMMUTABLE":
		msg = "cannot reassign an immutable array binding"
	case "ARRAY_MUT_REDECLARED":
		msg = "use mut only on the initial binding"
	}
	return msg
}
