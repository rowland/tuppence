package ir

import (
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

// LoopOutput records a binding on normal exit. Discards retain their
// underscore and definition site, but have no use.
type LoopOutput struct {
	Name            string
	Definition, Use Span
}

// LoopConstruction consumes the projected slot on normal exit, including
// zero iterations. A guarded return bypasses this operation entirely.
type LoopConstruction struct {
	LoopOutput
	Function FunctionID
	TypeName string
	Origin   Span
	head     string
	call     Span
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

func (p IndexedProgram) checkLoopProjection(fn Function, l *CheckedLoop, lhs *ast.OrdinalAssignmentLHS, expr ast.Expression) {
	l.Result = loopProjection(fn, lhs, expr)
	if l.Result < 0 {
		return
	}
	for _, id := range lhs.Identifiers {
		l.Outputs = append(l.Outputs, LoopOutput{Name: id.Name, Definition: parsedFunctionOriginNode(id, p.SourceFiles).Primary})
	}
	l.Outputs[l.Result].Use = parsedFunctionOriginNode(expr, p.SourceFiles).Primary
	l.outputs = slices.Clone(l.Outputs)
}

func (p IndexedProgram) loopConstruction(fn Function, l *CheckedLoop, lhs *ast.OrdinalAssignmentLHS, expr ast.Expression) {
	l.Result = -1
	n, ok := expr.(*ast.TypeConstructorCall)
	if !ok || n == nil || n.TypeReference == nil {
		return
	}
	call, args, ok := p.concreteCallHead(l.scope, n)
	if !ok || args == nil || args.PartialApplication || args.LabeledArgs != nil || args.Args == nil || len(args.Args.Args) != 1 {
		return
	}
	arg := args.Args.Args[0]
	if arg == nil || arg.Spread || nilBodyNode(arg.Expr) {
		return
	}
	t, ok := p.constructorTarget(call)
	ctor, found := p.functionByDeclaration(t.DefaultConstructor)
	if !ok || !found || t.ID != fn.Result {
		return
	}
	p.checkLoopProjection(fn, l, lhs, arg.Expr)
	if l.Result >= 0 {
		l.Construction = &LoopConstruction{
			LoopOutput: l.Outputs[l.Result], Function: ctor.ID,
			TypeName: call.Qualifier, Origin: call.Origin.Primary,
			head: call.Qualifier, call: call.Origin.Primary,
		}
	}
}

func (l *CheckedLoop) validOutputs(fn Function) bool {
	if len(l.Initial) == 1 {
		return l.Result == 0 && l.Outputs == nil && l.outputs == nil && l.Construction == nil
	}
	if l.Result < 0 || l.Result >= len(l.Initial) || len(l.Outputs) != len(l.Initial) || !slices.Equal(l.Outputs, l.outputs) {
		return false
	}
	owner := fn.Origin.Primary
	prev := owner.Start
	if n := len(l.Prefix); n > 0 {
		prev = l.Prefix[n-1].Value.Origin.End
	}
	for i, o := range l.Outputs {
		d := o.Definition
		if !owner.contains(d) || d.Start <= prev || d.End >= l.Origin.Start || d.End <= d.Start || d.End-d.Start != uint32(len(o.Name)) {
			return false
		}
		prev = d.End
		if i != l.Result {
			if o.Name != "_" || o.Use != (Span{}) {
				return false
			}
			continue
		}
		if o.Name == "_" || namedParameterIndex(fn.Parameters, o.Name) >= 0 || !owner.contains(o.Use) ||
			o.Use.Start <= l.Origin.End || o.Use.End <= o.Use.Start || o.Use.End-o.Use.Start != d.End-d.Start {
			return false
		}
		for _, local := range l.Prefix {
			if local.Name == o.Name {
				return false
			}
		}
	}
	return true
}

func (p IndexedProgram) validLoopProjection(fn Function, l *CheckedLoop) bool {
	if !l.validOutputs(fn) {
		return false
	}
	input := l.slotType(l.Result, 0)
	c := l.Construction
	if c == nil {
		return fn.Result == l.Integer && input == fn.Result
	}
	if fn.Result == l.Integer || l.indexRead() == nil || c.LoopOutput != l.Outputs[l.Result] || c.head != c.TypeName || c.call != c.Origin ||
		!fn.Origin.Primary.contains(c.Origin) || !c.Origin.contains(c.Use) ||
		l.Origin.End >= c.Origin.Start || c.Use.Start <= c.Origin.Start || c.Use.End >= c.Origin.End {
		return false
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
