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

// Open arguments are deliberately excluded from concrete overload lookup.
// Check the generic helper at the caller's definition site without creating
// a specialization or recording the caller's binder as a concrete type.
func (g *guardedBodyChecker) helperCall(n *ast.FunctionCall) TypeID {
	name := parsedBareName(n.Function)
	args := n.Arguments
	if name == "" || g.names[name].Valid() || n.ParameterTypes != nil || n.FunctionBlock != nil || args == nil || args.PartialApplication || args.LabeledArgs != nil || args.Args == nil {
		return 0
	}
	call := CallExpr{Scope: g.scope, Name: name, Origin: g.fn.Origin}
	for _, arg := range args.Args.Args {
		if arg == nil || arg.Spread {
			return 0
		}
		typ := g.expression(arg.Expr)
		if !typ.Valid() {
			return 0
		}
		call.Arguments = append(call.Arguments, CallArgument{Type: typ})
	}
	call.Origin = parsedFunctionOriginNode(n, g.p.SourceFiles)
	if !call.Origin.Valid() || !g.fn.Origin.Primary.contains(call.Origin.Primary) {
		return 0
	}
	callee, result := g.resolveHelper(call)
	if !result.Valid() {
		return 0
	}
	edge := OpenCall{Name: name, Callee: callee, TypeArgument: g.term, Result: result, Origin: call.Origin}
	for _, arg := range call.Arguments {
		edge.Arguments = append(edge.Arguments, arg.Type)
	}
	g.calls = append(g.calls, edge)
	return result
}

// OpenCall retains the definition-site target and the enclosing binder until
// specialization. Arguments are positional and already type-checked.
type OpenCall struct {
	Name         string
	Callee       FunctionID
	TypeArgument TypeID
	Arguments    []TypeID
	Result       TypeID
	Origin       Origin
}

func (p IndexedProgram) validOpenCall(owner Function, edge OpenCall) bool {
	decl, ok := p.Declarations.Find(owner.Declaration)
	term, found := p.Types.Find(edge.TypeArgument)
	if !ok || !found || !owner.Generic || owner.Effect != EffectPure || term.Kind != TypeGenericParameter || term.Declaration != owner.Declaration || !edge.Callee.Valid() || !edge.Result.Valid() || !edge.Origin.Valid() || !owner.Origin.Primary.contains(edge.Origin.Primary) {
		return false
	}
	g := guardedBodyChecker{p: &p, fn: owner, scope: decl.Scope, term: term.ID}
	call := CallExpr{Name: edge.Name, Scope: decl.Scope, Origin: edge.Origin}
	for _, id := range edge.Arguments {
		if !p.validTypeForGenericOwner(id, owner.Declaration, map[TypeID]bool{}, false) {
			return false
		}
		call.Arguments = append(call.Arguments, CallArgument{Type: id})
	}
	callee, result := g.resolveHelper(call)
	return callee == edge.Callee && result == edge.Result
}

func (g *guardedBodyChecker) resolveHelper(call CallExpr) (FunctionID, TypeID) {
	var selected Function
	best := int(^uint(0) >> 1)
	for _, f := range g.p.Functions {
		if !f.Generic || len(f.GenericParameters) != 1 {
			continue
		}
		decl, ok := g.p.Declarations.Find(f.Declaration)
		if !ok {
			continue
		}
		distance, visible := g.p.callVisibilityDistance(call, decl)
		if !visible || distance > best {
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
		t, ok := g.p.Types.Find(id)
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
		if !slices.ContainsFunc(g.fn.Requirements, func(have OperationRequirement) bool { return sameTupleOperation(have, needed) }) {
			return 0
		}
	}
	return substitute(f.Result)
}
