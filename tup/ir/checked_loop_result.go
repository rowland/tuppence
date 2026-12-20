package ir

import (
	"fmt"
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

// LoopOutput records a binding on normal exit. Discards retain their
// underscore and definition site, but have no use. Use identifies the
// first source read; terminal operations retain every individual read.
type LoopOutput struct {
	Name            string
	Definition, Use Span
}

// LoopConstruction consumes the projected slot on normal exit, including
// zero iterations. A guarded return bypasses this operation entirely.
type LoopConstruction struct {
	Binding LoopOutput // named result for a following stage; zero on return
	binding LoopOutput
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
		if len(fn.Parameters) == 0 || !p.checkedString(scope, fn.Result) {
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
	l.Result = loopProjection(fn, lhs, expr, l.continues())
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
	if l.Result < 0 || l.Result >= len(l.Initial) || l.Result >= len(l.Outputs) || !slices.Equal(l.Outputs, l.outputs) {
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
		if i != l.Result && l.continues() && o.Name != "_" {
			continue
		}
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
	// Publication requires a complete breakout. Diagnostic replay can
	// prove the selected construction independently of sibling slots.
	if len(l.Initial) != 1 && len(l.Outputs) != len(l.Initial) {
		return false
	}
	return (l.Construction == nil || l.indexRead() != nil) && p.validLoopExit(fn, l)
}

func (p IndexedProgram) validLoopExit(fn Function, l *CheckedLoop) bool {
	if !l.validOutputs(fn) {
		return false
	}
	input := l.slotType(l.Result, 0)
	c := l.Construction
	if c == nil {
		return !l.continues() && fn.Result == l.Integer && input == fn.Result
	}
	if c.Binding != c.binding || !l.continues() && c.Binding != (LoopOutput{}) {
		return false
	}
	if l.continues() {
		d := c.Binding.Definition
		if !fn.Origin.Primary.contains(d) || d.Start <= l.Origin.End || d.End <= d.Start || d.End >= c.Origin.Start || d.End-d.Start != uint32(len(c.Binding.Name)) {
			return false
		}
	}
	if fn.Result == l.Integer || c.LoopOutput != l.Outputs[l.Result] || c.head != c.TypeName || c.call != c.Origin ||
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

// Only normal exits extend the outer frame. Neither carried names nor
// step locals participate in this numbering.
func (l *CheckedLoop) extendOuter(fn *Function) bool {
	return l.extendOuterWithTerms(fn, nil)
}

// Open replay uses initializer terms rather than their concrete storage types.
func (l *CheckedLoop) slotTerm(i int, terms []TypeID) TypeID {
	if terms != nil {
		return terms[i]
	}
	return l.slotType(i, 0)
}

func (l *CheckedLoop) extendOuterWithTerms(fn *Function, terms []TypeID) bool {
	if l.Construction == nil {
		return false
	}
	for i, o := range l.Outputs {
		t := l.slotTerm(i, terms)
		if o.Name != "_" && (!t.Valid() || !bindLoopName(fn, 0, o.Name, t)) {
			return false
		}
	}
	return l.slotType(l.Result, 0).Valid() && bindLoopName(fn, 0, l.Construction.Binding.Name, l.ReturnType)
}

func (l *CheckedLoop) continues() bool {
	return l != nil && (l.Next != nil || l.Terminal != nil || l.Branch != nil)
}

func (l *CheckedLoop) continuationReads() []BodyUse {
	if l.Next != nil {
		return l.Next.parameters
	}
	var reads []BodyUse
	collect := func(r CheckedRegion) {
		for _, op := range r.Operations {
			reads = append(reads, op.Uses...)
		}
	}
	if c := l.Branch; c != nil {
		reads = append(reads, c.Condition)
		collect(c.True)
		collect(c.False)
	} else {
		collect(*l.Terminal)
	}
	return reads
}

// Each named projection has one consumer: the construction, a read in
// the next loop, or a terminal expression that may read it repeatedly.
func (l *CheckedLoop) stageUses(base int, diagnostics *[]Diagnostic) bool {
	record := diagnostics != nil
	// Count all later reads before diagnosing non-use. Inner slots expire
	// and may be reused by a later projection, so only count outer slots
	// already in scope at the reading stage.
	uses := map[int][]BodyUse{}
	outer := base
	for s := l; s != nil; s = s.Next {
		continues := s.continues()
		if len(s.terminalReads) != 0 && (s.Next != nil || !continues) {
			return false
		}
		if !continues {
			break
		}
		if s.Construction == nil {
			return false
		}
		for _, o := range s.Outputs {
			if o.Name != "_" {
				outer++
			}
		}
		outer++ // construction binding
		reads := s.continuationReads()
		if s.Next == nil {
			if record {
				s.terminalReads = reads
			} else if !slices.Equal(s.terminalReads, reads) {
				return false
			}
		}
		for _, u := range reads {
			if u.Parameter <= base || u.Parameter > outer {
				continue
			}
			uses[u.Parameter] = append(uses[u.Parameter], u)
		}
	}
	ok := true
	for ; l.continues(); l = l.Next {
		c := l.Construction
		link := func(o *LoopOutput) bool {
			reads, found := uses[base]
			if !found && record {
				*diagnostics = append(*diagnostics, parsedCallDiagnostic(Origin{Primary: o.Definition}, "BODY_UNUSED_BINDING", fmt.Sprintf("unused local binding %q", o.Name)))
			}
			if !found || l.Next != nil && len(reads) != 1 {
				return false
			}
			first := reads[0].Origin
			for _, u := range reads {
				if u.Name != o.Name || !l.nextOrigin.contains(u.Origin) || u.Origin.End-u.Origin.Start != uint32(len(o.Name)) {
					return false
				}
				if u.Origin.Start < first.Start {
					first = u.Origin
				}
			}
			if record {
				o.Use = first
			}
			return o.Use == first
		}
		for i, o := range l.Outputs {
			if o.Name == "_" {
				continue
			}
			base++
			if i == l.Result {
				if _, read := uses[base]; read {
					ok = false
				}
				continue
			}
			if !link(&l.Outputs[i]) || l.slotType(i, 0) != l.Integer {
				ok = false
			}
		}
		base++
		if !link(&c.Binding) {
			ok = false
		}
		if record {
			l.outputs = slices.Clone(l.Outputs)
			c.binding = c.Binding
		}
	}
	return ok
}
