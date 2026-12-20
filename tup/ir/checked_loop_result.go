package ir

import "github.com/rowland/tuppence/tup/ast"

// LoopConstruction consumes the projected slot on normal exit, including
// zero iterations. A guarded return bypasses this operation entirely.
type LoopConstruction struct {
	Function                FunctionID
	TypeName, Name          string
	Origin, Definition, Use Span
	source                  loopProjectionSource
}

type loopProjectionSource struct {
	slot                  int
	head, name            string
	call, definition, use Span
}

// Check scalar regions in a private frame; never change the published signature.
func (p IndexedProgram) loopInteger(fn Function, scope ScopeID) (integer TypeID, hasText bool, ok bool) {
	integer, ok = p.ResolveTypeName(scope, "Int")
	if !ok {
		return 0, false, false
	}
	if fn.Result != integer {
		if fn.Generic || len(fn.Parameters) == 0 || !p.checkedString(scope, fn.Result) {
			return 0, false, false
		}
		fn.Result = integer
	}
	if !fn.Generic {
		for _, param := range fn.Parameters {
			if param.Type != integer {
				return integer, true, p.checkedString(scope, param.Type) && p.scalarRegionSignature(fn, param.Type)
			}
		}
	}
	return integer, false, p.switchSignature(fn)
}

func (p IndexedProgram) loopConstruction(fn Function, scope ScopeID, lhs *ast.OrdinalAssignmentLHS, expr ast.Expression) (*LoopConstruction, int) {
	n, ok := expr.(*ast.TypeConstructorCall)
	if !ok || n == nil || n.TypeReference == nil {
		return nil, -1
	}
	call, args, ok := p.concreteCallHead(scope, n)
	if !ok || args == nil || args.PartialApplication || args.LabeledArgs != nil || args.Args == nil || len(args.Args.Args) != 1 {
		return nil, -1
	}
	arg := args.Args.Args[0]
	if arg == nil || arg.Spread || nilBodyNode(arg.Expr) {
		return nil, -1
	}
	slot := loopProjection(fn, lhs, arg.Expr)
	if slot < 0 {
		return nil, -1
	}
	t, ok := p.constructorTarget(call)
	ctor, found := p.functionByDeclaration(t.DefaultConstructor)
	if !ok || !found || t.ID != fn.Result {
		return nil, -1
	}
	id := lhs.Identifiers[slot]
	c := &LoopConstruction{Function: ctor.ID, TypeName: call.Qualifier, Name: id.Name, Origin: call.Origin.Primary, Definition: parsedFunctionOriginNode(id, p.SourceFiles).Primary, Use: parsedFunctionOriginNode(arg.Expr, p.SourceFiles).Primary}
	c.source = c.projection(slot)
	return c, slot
}

func (c LoopConstruction) projection(slot int) loopProjectionSource {
	return loopProjectionSource{slot, c.TypeName, c.Name, c.Origin, c.Definition, c.Use}
}

func (p IndexedProgram) validLoopProjection(fn Function, l *CheckedLoop) bool {
	input := l.slotType(l.Result, 0)
	c := l.Construction
	if c == nil {
		return fn.Result == l.Integer && input == fn.Result
	}
	if fn.Result == l.Integer || l.indexRead() == nil || len(l.Initial) < 2 || c.source != c.projection(l.Result) ||
		!fn.Origin.Primary.contains(c.Definition) || !fn.Origin.Primary.contains(c.Origin) || !c.Origin.contains(c.Use) ||
		c.Definition.End >= l.Origin.Start || l.Origin.End >= c.Origin.Start || c.Use.Start <= c.Origin.Start || c.Use.End >= c.Origin.End ||
		namedParameterIndex(fn.Parameters, c.Name) >= 0 {
		return false
	}
	for _, local := range l.Prefix {
		if local.Name == c.Name {
			return false
		}
	}
	call := CallExpr{Scope: l.scope, Qualifier: c.TypeName, Name: "new", Shorthand: true, Origin: Origin{Primary: c.Origin}, Arguments: []CallArgument{{Type: input}}}
	t, ok := p.constructorTarget(call)
	if !ok || t.ID != fn.Result || len(t.Elements) != 1 || t.Elements[0] != input {
		return false
	}
	ids := p.FindCallCandidates(call)
	if len(ids) != 1 || ids[0] != c.Function {
		return false
	}
	ctor, ok := p.findFunction(c.Function)
	if !ok || ctor.Declaration != t.DefaultConstructor || !p.validGeneratedConstructor(t) {
		return false
	}
	plan, ok := p.ResolveCallPlan(call, c.Function)
	return ok && plan.Rest == nil && len(plan.Arguments) == 1 && plan.Arguments[0].Adaptation == AdaptExact
}
