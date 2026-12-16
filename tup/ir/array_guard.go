package ir

import "github.com/rowland/tuppence/tup/ast"

// ArrayGuard is a one-arm conditional returning directly from the function.
// Condition preserves ordered short-circuit truth tests. Only one of
// Init, Local, Call and Parameter supplies the value on the taken path.
type ArrayGuard struct {
	Site      Span
	Condition ArrayCondition
	Value     Span
	Type      TypeID
	Init      *ArrayInit
	Local     uint32
	Call      ExprID
	Parameter string
}

func (p *IndexedProgram) collectArrayGuard(body parsedCallBody, stmt ast.Statement, locals arrayLocals, visit func(parsedCallSite)) bool {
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
		if target.Kind != TypeUnion && target.Kind != TypeAny && locals.source(ret.Expression) != nil {
			at := parsedFunctionOriginNode(ret.Expression, p.SourceFiles)
			p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(at, "ARRAY_TYPE_MISMATCH", "array guard does not match the function result type"))
			return true
		}
		return false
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
	var tests []ArrayCondition
	for _, branch := range path {
		test, bad := arrayCondition(branch.Conditions[0], fn)
		if bad != nil {
			at = parsedFunctionOriginNode(bad, p.SourceFiles)
			return fail("ARRAY_GUARD_UNSUPPORTED", "expected a parameter, boolean literal or logical guard")
		}
		tests = append(tests, test)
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
	} else if name := parsedBareName(expr); name != "" && namedParameterIndex(fn.Parameters, name) >= 0 {
		g.Parameter = name
		g.Type = fn.Parameters[namedParameterIndex(fn.Parameters, name)].Type
	} else if source := locals.source(expr); source != nil {
		key := parsedFunctionOriginNode(source, p.SourceFiles).Primary.Start
		if local := fn.arrayLocal(key); local != nil {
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
	if !expected.Valid() {
		if t, ok := p.Types.Find(g.Type); !ok || t.Kind != TypeArray {
			return fail("ARRAY_GUARD_UNSUPPORTED", "expected an array on each inferred exit")
		}
	} else if !p.acceptsArrayExit(fn, g.Type) {
		return fail("ARRAY_TYPE_MISMATCH", "guard must return the declared array type")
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
		end = g.Site.End
		count := 0
		if g.Init != nil {
			count++
			typ, _ := p.Types.Find(g.Type)
			at := g.Init.Origin.Primary
			if !fn.Origin.Primary.contains(at) || at != g.Value && at.End > g.Site.Start || !p.validArraySource(fn, g.Init, typ, scope) {
				return false
			}
		}
		if g.Local != 0 {
			count++
			local := fn.arrayLocal(g.Local)
			if local == nil || local.site().End > g.Site.Start || local.Type != g.Type {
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

// A chain of single-arm guards with no intervening statements is a
// short-circuit conjunction. Keep the original return and outer extent.
func arrayGuardReturn(stmt ast.Statement) ([]*ast.IfExpression, *ast.ReturnExpression) {
	n, _ := stmt.(*ast.IfExpression)
	var path []*ast.IfExpression
	for n != nil && !n.HasElse && len(n.Conditions) == 1 && len(n.Blocks) == 1 && n.Blocks[0] != nil {
		block := n.Blocks[0].Body
		if block == nil || len(block.Statements) != 0 {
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

// Do not let a valid early return hide an incompatible normal exit.
func (p *IndexedProgram) checkGuardTail(fn Function, tail ast.Expression, scope ScopeID) {
	if len(fn.ArrayGuards) == 0 || fn.BodyArray != nil || fn.ArrayReturn != nil || fn.ReturnedArray != 0 {
		return
	}
	bad := tail == nil
	if _, _, ok := arrayScalar(tail); ok {
		bad = true
	}
	if i := namedParameterIndex(fn.Parameters, parsedBareName(tail)); i >= 0 && parsedBareName(tail) != "" {
		bad = !p.sameArrayShape(fn.Parameters[i].Type, fn.arrayTailType())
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
