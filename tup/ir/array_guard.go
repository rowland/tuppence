package ir

import (
	"maps"
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

// ArrayGuard is a one-arm conditional returning directly from the function.
// Condition preserves ordered short-circuit truth tests. Only one of
// Init, Local, Call and Parameter supplies the value on the taken path.
type ArrayGuard struct {
	Site      Span
	Condition ArrayCondition
	Blocks    []ArrayGuardBlock
	Value     Span
	Type      TypeID
	Init      *ArrayInit
	Local     uint32
	Call      ExprID
	Parameter string
}

func (p *IndexedProgram) rejectArrayGuardResult(ret *ast.ReturnExpression, locals localBindings) bool {
	if ret == nil || locals.source(ret.Expression) == nil {
		return false
	}
	at := parsedFunctionOriginNode(ret.Expression, p.SourceFiles)
	p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(at, "ARRAY_TYPE_MISMATCH", "array guard does not match the function result type"))
	return true
}

func (p *IndexedProgram) collectArrayGuard(body parsedCallBody, stmt ast.Statement, locals localBindings, visit func(parsedCallSite)) bool {
	path, ret := arrayGuardReturn(stmt)
	if ret == nil {
		return false
	}
	fn := p.Functions[body.index]
	target, known := p.Types.Find(fn.arrayTailType())
	if !known {
		return false
	}
	if target.Kind != TypeArray && !fn.DeclaredArrayUnion {
		return target.Kind != TypeUnion && target.Kind != TypeAny && p.rejectArrayGuardResult(ret, locals)
	}
	n := path[0]
	// A bare return has no operand span. Anchor it to the enclosing guard.
	at := parsedFunctionOriginNode(n, p.SourceFiles)
	if ret.Expression != nil {
		at = parsedFunctionOriginNode(ret.Expression, p.SourceFiles)
	}
	g := ArrayGuard{Site: parsedFunctionOriginNode(n, p.SourceFiles).Primary, Value: at.Primary}
	fail := func(code, message string) bool {
		p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(at, code, message))
		return true
	}
	var pending []ast.Expression
	for _, branch := range path {
		if len(branch.Blocks[0].Body.Statements) > 0 {
			// A rejected path must not leave branch-local producers or constructors.
			saved := *p
			*p = p.guardProbe()
			defer func() {
				if len(p.Diagnostics) > len(saved.Diagnostics) {
					saved.Diagnostics = p.Diagnostics
					*p = saved
				} else {
					saved.publishProbe(*p)
					*p = saved
				}
			}()
			locals = maps.Clone(locals)
			g.Blocks = make([]ArrayGuardBlock, 0, len(path))
			break
		}
	}
	outerVisit := visit
	visit = func(site parsedCallSite) {
		// A generic-only consumer needs the computed binding first. A concrete
		// consumer can instead supply its element context at the use site.
		if node, ok := site.expr.(*ast.FunctionCall); ok && len(pending) > 0 && node.Arguments != nil {
			builder := arrayBuilder{p: p, scope: body.callScope, owner: p.Functions[body.index]}
			if builder.genericArrayUse(node) && locals.visitArguments(node.Arguments, func(_ string, source ast.Expression) bool {
				return slices.Contains(pending, source) && !p.materializeGuardLocal(body, source)
			}) {
				return
			}
		}
		site.locals = locals
		outerVisit(site)
	}
	var tests []ArrayCondition
	for _, branch := range path {
		test, bad := arrayCondition(branch.Conditions[0], fn, locals)
		if bad != nil {
			at = parsedFunctionOriginNode(bad, p.SourceFiles)
			return fail("ARRAY_GUARD_UNSUPPORTED", "expected a parameter, boolean literal or logical guard")
		}
		tests = append(tests, test)
		if g.Blocks != nil {
			block := ArrayGuardBlock{Site: parsedFunctionOriginNode(branch, p.SourceFiles).Primary}
			if !p.guardBindings(body, branch.Blocks[0].Body, locals, visit, &block, &pending) {
				return true
			}
			g.Blocks = append(g.Blocks, block)
			fn = p.Functions[body.index]
		}
	}
	g.Condition = tests[0]
	if len(tests) > 1 {
		g.Condition = ArrayCondition{Op: "&&", Operands: tests}
	}
	expected := fn.Result
	if body.declaration.Type.InferredReturn {
		expected = 0
	}
	expr := ret.Expression
	if node, call := expr.(*ast.FunctionCall); call {
		before := len(p.Diagnostics)
		walkParsedCallExpression(node, visit)
		if len(p.Diagnostics) != before {
			return true
		}
		arg, ok := p.nestedArrayArgument(body.callScope, node)
		if ok {
			g.Type = arg.Type
			g.Call = arg.FromCall
		}
	} else if name := parsedBareName(expr); name != "" && locals.source(expr) == nil && namedParameterIndex(fn.Parameters, name) >= 0 {
		g.Parameter = name
		g.Type = fn.Parameters[namedParameterIndex(fn.Parameters, name)].Type
	} else if source := locals.source(expr); source != nil {
		key := parsedFunctionOriginNode(source, p.SourceFiles).Primary.Start
		if param := parsedBareName(source); param != "" && namedParameterIndex(fn.Parameters, param) >= 0 {
			g.Parameter = param
			g.Type = fn.Parameters[namedParameterIndex(fn.Parameters, param)].Type
		} else if local := fn.arrayLocal(key); local != nil {
			g.Local = key
			g.Type = local.Type
		} else if _, call := source.(*ast.FunctionCall); !call {
			builder := arrayBuilder{p: p, owner: fn, scope: body.callScope, add: p.callBodyAllocator(), cache: arrayConstructors{}}
			id, init, d := builder.buildArrayExit(source, expected)
			if d != nil {
				p.Diagnostics = append(p.Diagnostics, *d)
				return true
			}
			g.Type = id
			if source != expr && !templateArray(source) {
				p.bindArray(fn.ID, ArrayLocal{Type: id, Init: *init})
				g.Local = key
			} else {
				g.Init = init
			}
		}
	}
	if name := parsedBareName(expr); name != "" && !g.Type.Valid() && fn.guardName(name) {
		return fail("ARRAY_BLOCK_SCOPE", "array binding is not visible outside its guard")
	}
	if !expected.Valid() {
		if t, ok := p.Types.Find(g.Type); !ok || t.Kind != TypeArray {
			return fail("ARRAY_GUARD_UNSUPPORTED", "expected an array on each inferred exit")
		}
	} else if !p.acceptsArrayExit(fn, g.Type) {
		return fail("ARRAY_TYPE_MISMATCH", "guard must return the declared array type")
	}
	for _, source := range pending {
		if !p.materializeGuardLocal(body, source) {
			return true
		}
	}
	owner := &p.Functions[body.index]
	owner.ArrayGuards = append(owner.ArrayGuards, g)
	return true
}

func (p IndexedProgram) validArrayGuards(fn Function, scope ScopeID) bool {
	if !p.validArrayJoin(fn) {
		return false
	}
	if len(fn.ArrayGuards) == 0 {
		return true
	}
	if fn.Generic || fn.ResultPending {
		return false
	}
	if inner, ok := p.functionBodyScope(fn.ID); ok {
		scope = inner
	}
	var end uint32
	for _, g := range fn.ArrayGuards {
		if !g.Site.Valid() || g.Site.Start < end || !fn.Origin.Primary.contains(g.Site) || !g.Value.Valid() || !g.Site.contains(g.Value) || !g.Condition.valid(fn, g.Site.End-g.Site.Start) {
			return false
		}
		if !g.validBlocks() {
			return false
		}
		end = g.Site.End
		count := 0
		if g.Init != nil {
			count++
			typ, _ := p.Types.Find(g.Type)
			at := g.Init.Origin.Primary
			if !fn.Origin.Primary.contains(at) || at != g.Value && !fn.guardSourceVisible(g, at) || !p.validArraySource(fn, g.Init, typ, scope) {
				return false
			}
		}
		if g.Local != 0 {
			count++
			local := fn.arrayLocal(g.Local)
			if local == nil || !fn.guardSourceVisible(g, local.site()) || local.Type != g.Type {
				return false
			}
		}
		if g.Parameter != "" {
			count++
			i := namedParameterIndex(fn.Parameters, g.Parameter)
			if i < 0 || fn.Parameters[i].Type != g.Type {
				return false
			}
		}
		if g.Call.Valid() {
			count++
			call, ok := p.Calls.Find(g.Call)
			if !ok || call.Scope != scope || call.Origin.Primary != g.Value {
				return false
			}
			id, ok := p.arrayCallResult(call)
			if !ok || id != g.Type {
				return false
			}
		}
		if count != 1 {
			return false
		}
	}
	return true
}

// Keep each branch so bindings execute only after its test succeeds.
func arrayGuardReturn(stmt ast.Statement) ([]*ast.IfExpression, *ast.ReturnExpression) {
	n, _ := stmt.(*ast.IfExpression)
	var path []*ast.IfExpression
	for n != nil && !n.HasElse && len(n.Conditions) == 1 && len(n.Blocks) == 1 && n.Blocks[0] != nil {
		block := n.Blocks[0].Body
		if block == nil {
			break
		}
		path = append(path, n)
		if ret, ok := block.Expression.(*ast.ReturnExpression); ok {
			return path, ret
		}
		n, _ = block.Expression.(*ast.IfExpression)
	}
	return nil, nil
}

// Follow immutable aliases at their definition sites. Only assignments in
// the enclosing block can shadow a formal on the fallthrough path.
func guardTailParameter(fn Function, statements []ast.Statement, tail ast.Expression) string {
	name := parsedBareName(tail)
	for i := len(statements) - 1; i >= 0 && name != ""; i-- {
		bind, ok := statements[i].(*ast.Assignment)
		if !ok {
			continue
		}
		switch lhs := bind.Left.(type) {
		case *ast.OrdinalAssignmentLHS:
			if !slices.ContainsFunc(lhs.Identifiers, func(id *ast.Identifier) bool { return id.Name == name }) {
				continue
			}
			if bind.Mut || len(lhs.Identifiers) != 1 || lhs.RestOperator != nil {
				return ""
			}
			name = parsedBareName(bind.Right)
		case *ast.LabeledAssignmentLHS:
			if slices.ContainsFunc(lhs.Renames, func(r ast.Rename) bool { return r.Name() == name }) {
				return ""
			}
		}
	}
	if namedParameterIndex(fn.Parameters, name) < 0 {
		return ""
	}
	return name
}

// Do not let a valid early return hide an incompatible normal exit.
func (p *IndexedProgram) checkGuardTail(fn *Function, tail ast.Expression, scope ScopeID, parameter string) {
	if len(fn.ArrayGuards) == 0 || fn.BodyArray != nil || fn.ArrayReturn != nil || fn.ReturnedArray != 0 {
		return
	}
	bad := tail == nil
	if _, _, ok := arrayScalar(tail); ok {
		bad = true
	}
	if i := namedParameterIndex(fn.Parameters, parameter); i >= 0 && parameter != "" {
		id := fn.Parameters[i].Type
		bad = !p.sameArrayShape(id, fn.arrayTailType())
		if !bad {
			fn.ArrayTailParameter = parameter
			// Separate signature annotations can allocate distinct array IDs.
			if id != fn.Result {
				fn.ArrayTail = id
			}
		}
	}
	if node, ok := tail.(*ast.FunctionCall); ok {
		at := parsedFunctionOriginNode(node, p.SourceFiles).Primary
		for _, call := range p.Calls {
			if call.Scope != scope || call.Origin.Primary != at {
				continue
			}
			ids := p.FindCallCandidates(call)
			if len(ids) == 1 {
				callee, _ := p.Functions.Find(ids[0])
				if !callee.Generic && !callee.ResultPending {
					bad = !p.sameArrayShape(callee.Result, fn.Result)
				}
			}
			break
		}
	}
	if bad {
		at := fn.Origin
		if tail != nil {
			at = parsedFunctionOriginNode(tail, p.SourceFiles)
		}
		p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(at, "ARRAY_TYPE_MISMATCH", "final expression does not match the declared array type"))
	}
}
