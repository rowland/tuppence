package ir

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/rowland/tuppence/tup/ast"
)

// CheckedLoop starts with Initial, tests before each step and yields the
// zero-based Result slot on a false test. All step operands see the old state.
// One-based slots: formals, prefix bindings, preceding stage outputs and
// constructions, carried state, then step locals. Initial sees only the
// outer frame. Shadowing never renumbers slots.
type CheckedLoop struct {
	// Next continues in the outer frame, extended by non-discard Outputs
	// in logical order, then Construction.Binding. Inner slots expire.
	Next                *CheckedLoop
	Terminal            *CheckedRegion // ordinary result after a named construction, instead of Next
	Branch              *LoopBranch    // alternative terminal with two exclusive result regions
	nextOrigin          Span
	Origin              Span
	Prefix              []CheckedLoopLocal
	Guards              []CheckedLoopGuard // source order, interleaved with Prefix by After
	guardSites          []Span
	Initial             []CheckedRegion
	Condition           CheckedRegion
	Truth               TruthPlan
	Locals              []CheckedLoopLocal
	Step                []CheckedRegion
	Outputs             []LoopOutput // logical slot order; nil for a terminal loop
	Result              int
	Integer, ReturnType TypeID
	Construction        *LoopConstruction
	owner               FunctionID
	scope               ScopeID
	names               []string
	outputs             []LoopOutput       // independent source evidence
	shifts              []arrayRelaySource // ordered source proof independent of selected plans
	updateBindings      []loopUpdateBinding
	updateCarry         BodyUse
	operands            []BodyUse // all source-selected operands, independent of the parameter summary
	parameters          []BodyUse // slot reads for projection accounting across stages
	terminalReads       []BodyUse // terminal operands in operation order, after inner slots expire
}

// A guard exits before the remaining prefix bindings and initializers.
type CheckedLoopGuard struct {
	After               int // number of prefix slots in scope
	Origin, GuardReturn Span
	Condition           CheckedRegion
	Logical             string
	Right               *CheckedRegion
	logicalSource       string
	Truth               TruthPlan
	True                BodyOperation
	literal             string
}

// stageReads preserves source order within one stage. The continuation
// has its own evidence after this stage's inner slots expire.
func (l *CheckedLoop) stageReads() (operands, parameters []BodyUse) {
	collect := func(r CheckedRegion) {
		for u := range r.orderedUses {
			operands = append(operands, u)
			if u.Parameter != 0 {
				parameters = append(parameters, u)
			}
		}
	}
	guards := l.Guards
	for i := 0; i <= len(l.Prefix); i++ {
		for len(guards) > 0 && guards[0].After == i {
			g := guards[0]
			collect(g.Condition)
			if g.Right != nil {
				collect(*g.Right)
			}
			guards = guards[1:]
		}
		if i < len(l.Prefix) {
			collect(l.Prefix[i].Value)
		}
	}
	for _, r := range l.Initial {
		collect(r)
	}
	collect(l.Condition)
	for _, v := range l.Locals {
		collect(v.Value)
	}
	for _, r := range l.Step {
		collect(r)
	}
	return operands, parameters
}

func (l *CheckedLoop) parameterReads() []BodyUse {
	_, parameters := l.stageReads()
	return parameters
}

// The stage owns the ordered definitions independently of replaceable
// regions. Producers have no alias source; their operands belong to shifts.
type loopUpdateBinding struct {
	name       string
	definition Span
	source     BodyUse
}

type CheckedLoopLocal struct {
	Name       string
	Definition Span
	Value      CheckedRegion

	// Independent spelling and location of the literal source or guarded exit.
	literal     string
	literalSite Span
}

func (op BodyOperation) loopLiteral() (string, Span) {
	if op.Index != nil {
		op = op.Index.Fallback
	}
	if s := op.StringLiteral; s != nil {
		return s.Text, op.Origin
	}
	return "", Span{}
}

// LoopBody returns a detached checked loop for the lexical Int identity.
func (p IndexedProgram) LoopBody(id FunctionID, integer TypeID) (*CheckedLoop, bool) {
	fn, ok := p.findFunction(id)
	if !ok || fn.loop == nil || integer != fn.loop.Integer || !p.validLoopBody(fn) {
		return nil, false
	}
	return fn.loop.cloneStages(), true
}

func (l *CheckedLoop) cloneStages() *CheckedLoop {
	if l == nil {
		return nil
	}
	out := *l
	out.Next = l.Next.cloneStages()
	if l.Branch != nil {
		c := *l.Branch
		c.True, c.False = c.True.clone(), c.False.clone()
		out.Branch = &c
	}
	if l.Terminal != nil {
		r := l.Terminal.clone()
		out.Terminal = &r
	}
	if out.Construction != nil {
		c := *out.Construction
		out.Construction = &c
	}
	out.names = slices.Clone(out.names)
	out.Outputs = slices.Clone(out.Outputs)
	out.outputs = slices.Clone(out.outputs)
	out.operands = slices.Clone(out.operands)
	out.parameters = slices.Clone(out.parameters)
	out.shifts = slices.Clone(out.shifts)
	out.updateBindings = slices.Clone(out.updateBindings)
	out.terminalReads = slices.Clone(out.terminalReads)
	out.Condition = out.Condition.clone()
	out.guardSites = slices.Clone(l.guardSites)
	out.Guards = slices.Clone(l.Guards)
	for i := range out.Guards {
		g := &out.Guards[i]
		g.Condition = g.Condition.clone()
		if g.Right != nil {
			right := g.Right.clone()
			g.Right = &right
		}
		literal := *g.True.StringLiteral
		g.True.StringLiteral = &literal
	}
	out.Prefix = cloneLoopLocals(out.Prefix)
	out.Locals = cloneLoopLocals(out.Locals)
	out.Initial = slices.Clone(out.Initial)
	out.Step = slices.Clone(out.Step)
	for i := range out.Initial {
		out.Initial[i] = out.Initial[i].clone()
		out.Step[i] = out.Step[i].clone()
	}
	return &out
}

func cloneLoopLocals(locals []CheckedLoopLocal) []CheckedLoopLocal {
	out := slices.Clone(locals)
	for i := range out {
		out[i].Value = out[i].Value.clone()
	}
	return out
}

// Extend only the region's view, never the callable signature. Initializers
// have already been checked, so a carried binding can shadow an outer formal.
func (l *CheckedLoop) frame(fn Function) (Function, bool) {
	return l.frameWithTerms(fn, nil)
}

func (l *CheckedLoop) frameWithTerms(fn Function, terms []TypeID) (Function, bool) {
	base := len(fn.Parameters)
	fn.Parameters = slices.Clone(fn.Parameters)
	complete := true
	for i, name := range l.names {
		if !bindLoopName(&fn, base, name, l.slotTerm(i, terms)) {
			// Preserve slot numbering and the first binding on a duplicate.
			// The partial frame is usable only for diagnostics.
			fn.Parameters = append(fn.Parameters, FunctionParameter{})
			complete = false
		}
	}
	return fn, complete
}

// Hide outer spellings without changing the slot of any earlier read.
func bindLoopName(frame *Function, base int, name string, typ TypeID) bool {
	if name == "" || name == "_" || name == "it" || invalidTupleElementName([]string{name}) >= 0 {
		return false
	}
	if i := namedParameterIndex(frame.Parameters, name); i >= 0 {
		if i >= base {
			return false
		}
		frame.Parameters[i].Name = ""
	}
	frame.Parameters = append(frame.Parameters, FunctionParameter{Name: name, Type: typ})
	return true
}

func (p IndexedProgram) validLoopBody(fn Function) bool {
	return p.validateLoop(fn, nil, nil)
}

// Selection and snapshot validation share the concrete regions. Selection
// additionally checks the caller's evidence against the open terms.
func (p IndexedProgram) validateLoop(fn Function, evidence []GenericOperationEvidence, pendingReceivers map[ExprID]FunctionID) bool {
	// A corrupt call can resolve back to a loop already under validation.
	// The stack travels with this value copy, so siblings are unaffected.
	if slices.Contains(p.loopStack, fn.ID) {
		return false
	}
	p.loopStack = append(slices.Clip(p.loopStack), fn.ID)
	l := fn.loop
	d, ok := p.findDeclaration(fn.Declaration)
	if !ok || d.OwnerType.Valid() || l == nil || !fn.Valid() || !fn.Origin.Primary.contains(l.Origin) {
		return false
	}
	parent, ok := p.findScope(d.Scope)
	if !ok || !parent.Initial {
		return false
	}
	scope, found := p.functionBodyScope(fn.ID)
	if !found {
		scope = d.Scope
	}
	integer, hasText, ok := p.loopInteger(fn, scope)
	if !ok || integer != l.Integer || l.ReturnType != fn.Result || l.scope != scope || !p.validLoopProjection(fn, l) {
		return false
	}
	formalCount := len(fn.Parameters)
	result := fn.Result
	declaration := fn
	if fn.Generic {
		fn = loopFrame(fn, integer)
	}
	fn.Result = integer // scalar regions, not the enclosing return
	allowIndex := len(fn.Parameters) > 0 && p.indexResult(fn)
	for _, in := range p.Intrinsics {
		if in.Owner == fn.ID {
			return false
		}
	}
	prev := fn.Origin.Primary.Start
	saved := loopComparisons{}
	for ; l != nil; l = l.Next {
		if l.Next != nil && (l.Terminal != nil || l.Branch != nil || l.nextOrigin != l.Next.Origin || l.Construction == nil) {
			return false
		}
		if !p.validLoopStage(&fn, l, scope, prev, hasText, allowIndex, pendingReceivers, saved) {
			return false
		}
		if l.Next == nil {
			if c := l.Branch; c != nil {
				fn.Result = result
				if l.Terminal != nil || !l.extendOuter(&fn) || c.Origin != l.nextOrigin || !fn.Origin.Primary.contains(c.Origin) || c.Origin.Start <= l.Construction.Origin.End || !p.validLoopBranch(fn, scope, c, saved) {
					return false
				}
				delete(saved, c.Condition.Parameter)
			} else if r := l.Terminal; r != nil {
				fn.Result = result
				if !l.extendOuter(&fn) || r.Origin != l.nextOrigin || !fn.Origin.Primary.contains(r.Origin) || r.Origin.Start <= l.Construction.Origin.End || r.Switch != nil || !p.validRegion(fn, scope, *r) {
					return false
				}
			} else if l.nextOrigin != (Span{}) {
				return false
			}
			// Keep prefix evidence until both prefix and terminal choices have been checked.
			for _, local := range fn.loop.Prefix {
				for _, op := range local.Value.Operations {
					if op.Choice != nil && len(op.Uses) == 1 {
						delete(saved, op.Uses[0].Parameter)
					}
				}
			}
			// Replay open terms only after validating the complete stage chain,
			// including its widths, forward links and source-selected reads.
			return len(saved) == 0 && fn.loop.stageUses(len(fn.loop.Prefix)+formalCount, nil) &&
				(!declaration.Generic || p.validLoopTerms(declaration, evidence))
		}
		if !l.extendOuter(&fn) {
			return false
		}
		prev = l.Construction.Origin.End
		hasText = true
		next := l.Next
		outer := fn
		outer.Result = result
		if next.owner != fn.ID || next.scope != scope || next.Integer != integer || next.ReturnType != result ||
			len(next.Prefix) != 0 || !fn.Origin.Primary.contains(next.Origin) || len(next.Initial) < 2 ||
			len(next.Step) != len(next.Initial) || len(next.names) != len(next.Initial) ||
			len(next.Outputs) == 0 || next.Outputs[0].Definition.Start <= prev || !p.validLoopProjection(outer, next) {
			return false
		}
	}
	return false
}

func (p IndexedProgram) validLoopStage(outer *Function, l *CheckedLoop, scope ScopeID, prev uint32, hasText, allowIndex bool, pendingReceivers map[ExprID]FunctionID, comparisons loopComparisons) bool {
	fn := *outer
	integer := fn.Result
	owner := fn.Origin.Primary
	// The guarded read supplies one conversion or one linear update chain.
	var sourceSlot, consumers int
	var collection, payload TypeID
	var origins loopOrigins
	var shifted int
	finished := false
	shift := func(frame Function, r CheckedRegion) bool {
		op := r.Operations[0]
		if finished || len(r.Operations) > len(l.shifts)-shifted || len(op.Uses) != 2 {
			return false
		}
		input := op.Uses[0].Parameter
		if origins[input].payload {
			input = op.Uses[1].Parameter
		}
		if input < 1 || input > len(frame.Parameters) ||
			!p.validLoopShift(frame, scope, r, frame.Parameters[input-1].Type, origins, payload, l.shifts[shifted:]) {
			return false
		}
		if shifted == 0 {
			// A simultaneous step may swap two carried reservations.
			if origins[input].carried == 0 {
				return false
			}
			consumers++
		} else if origins[input].shift != shifted {
			return false // cannot branch from a stale result or restart at the reservation
		}
		shifted += len(r.Operations)
		return true
	}
	bindingsLeft := l.updateBindings
	var carry BodyUse
	// Formals or a preceding construction supply a nonliteral collection. Resolve the
	// saved slot before extending the frame; validIndexRead checks the use
	// again after prefix, carried and local bindings have shadowed names.
	formals := fn.Parameters
	if hasText && l.indexSource() < 0 {
		x := l.indexRead()
		if x == nil || x.parameters[0] < 1 || x.parameters[0] > len(formals) {
			return false
		}
		sourceSlot = x.parameters[0]
		collection = formals[sourceSlot-1].Type
	}
	step := false
	ordered := func(f Function, r CheckedRegion) bool {
		if r.Switch != nil || !owner.contains(r.Origin) || r.Origin.Start <= prev || !p.validRegionWithComparisons(f, scope, r, comparisons) {
			return false
		}
		// validRegion checked the receiver use and validBodyReference matched
		// its argument against the exact visible slot in f.Parameters.
		if len(pendingReceivers) != 0 {
			for _, op := range r.Operations {
				if pendingReceivers[op.Call] == f.ID {
					delete(pendingReceivers, op.Call)
				}
			}
		}
		prev = r.Origin.End
		if sourceSlot == 0 && !hasText {
			return true
		}
		for _, op := range r.Operations {
			for _, u := range op.Uses {
				if u.Parameter == 0 {
					continue
				}
				if origins[u.Parameter].shift != 0 || u.Parameter == sourceSlot || hasText && u.Parameter > 0 && u.Parameter <= len(formals) && formals[u.Parameter-1].Type != integer {
					return false
				}
				if origins[u.Parameter].payload {
					callee, ok := p.findFunction(op.Plan.Function)
					if !step || !ok || !indexConsumerPlan(callee, op.Plan, payload) || len(op.Uses) != 1 {
						return false
					}
					consumers++
				}
			}
		}
		return true
	}
	condition := func(frame Function, r CheckedRegion, plan TruthPlan) bool {
		if len(r.Operations) != 1 {
			return false
		}
		op := r.Operations[0]
		frame.Result = op.Result
		if !ordered(frame, r) {
			return false
		}
		truth, ok := p.comparisonTruth(scope, op, nil)
		return ok && truth == plan
	}
	if len(l.Guards) != len(l.guardSites) || len(l.Guards) > 0 && (!allowIndex || l != fn.loop || l.ReturnType == integer) {
		return false
	}
	guard := 0
	bindings := func(frame *Function, locals []CheckedLoopLocal, prefix bool) bool {
		base := len(frame.Parameters)
		for i := 0; i <= len(locals); i++ {
			for prefix && guard < len(l.Guards) && l.Guards[guard].After == i {
				g := &l.Guards[guard]
				ret := g.GuardReturn
				if g.Origin != l.guardSites[guard] || g.Logical != g.logicalSource || (g.Logical != "") != (g.Right != nil) ||
					!owner.contains(g.Origin) || g.Origin.Start <= prev || g.Condition.Origin.Start <= g.Origin.Start || !condition(*frame, g.Condition, g.Truth) ||
					g.Right != nil && !condition(*frame, *g.Right, g.Truth) ||
					!validGuardReturn(g.Origin, ret, prev, g.True) || !ret.contains(g.True.Origin) ||
					g.True.StringLiteral == nil || g.True.StringLiteral.Text != g.literal || !p.validIndexFallback(scope, l.ReturnType, g.True) {
					return false
				}
				prev = g.Origin.End
				guard++
			}
			if i == len(locals) {
				break
			}
			local := locals[i]
			d := local.Definition
			if !owner.contains(d) || d.Start <= prev || d.End <= d.Start || d.End-d.Start != uint32(len(local.Name)) {
				return false
			}
			prev = d.End
			// A bare literal or folded template is not a fixed Int binding.
			r := local.Value
			if r.constructor.Valid() || len(r.Operations) == 0 {
				return false
			}
			op := r.Operations[0]
			if text, site := op.loopLiteral(); text != local.literal || site != local.literalSite {
				return false
			}
			typ := fn.Result
			alias := r.carryName != "" && len(op.Uses) == 1
			if op.Shift != nil || alias {
				binding := loopUpdateBinding{name: local.Name, definition: d}
				if alias {
					binding.source = op.Uses[0]
					if _, known := origins[binding.source.Parameter]; !known {
						return false
					}
				}
				if len(bindingsLeft) == 0 || bindingsLeft[0] != binding {
					return false
				}
				bindingsLeft = bindingsLeft[1:]
			}
			if op.Shift != nil {
				if prefix || !owner.contains(r.Origin) || r.Origin.Start <= prev || !shift(*frame, r) {
					return false
				}
				origins.bind(len(frame.Parameters)+1, shifted, BodyUse{})
				typ = r.Operations[len(r.Operations)-1].Result
				prev = r.Origin.End
			} else if alias {
				// Each alias reads an earlier proven slot, not the provider again.
				if !owner.contains(r.Origin) || r.Origin.Start <= prev || !validArrayCarry(*frame, r, op.Result) {
					return false
				}
				origins.bind(len(frame.Parameters)+1, shifted, op.Uses[0])
				typ = op.Result
				prev = r.Origin.End
			} else if op.StringLiteral != nil || op.Index != nil {
				if !allowIndex || len(r.Operations) != 1 || r.Switch != nil || !owner.contains(r.Origin) ||
					r.Origin.Start <= prev || r.Origin.End <= r.Origin.Start || op.Origin != r.Origin ||
					!op.indexValueOnly() || namedParameterIndex(frame.Parameters, local.Name) >= 0 {
					return false
				}
				typ = op.Result
				if prefix {
					if sourceSlot != 0 || !p.validIndexSource(scope, op) {
						return false
					}
					sourceSlot, collection = base+i+1, typ
				} else {
					b := CheckedBody{Owner: fn.ID, Scope: scope}
					keySlot := origins.keySlot(base, len(frame.Parameters))
					if sourceSlot == 0 || origins == nil || payload.Valid() || keySlot <= base {
						return false
					}
					key := locals[keySlot-base-1].Value.Operations
					if !key[len(key)-1].Call.Valid() || !p.validIndexRead(*frame, &b, 0, op, collection, l.ReturnType) ||
						op.Uses[0].Parameter != sourceSlot || op.Uses[1].Parameter != keySlot {
						return false
					}
					payload = typ
					origins[len(frame.Parameters)+1] = loopSlotOrigin{payload: true}
				}
				prev = r.Origin.End
			} else if comparisons != nil && len(r.Operations) == 1 && op.Result != integer {
				saved := *frame
				saved.Result = op.Result
				if !ordered(saved, r) {
					return false
				}
				if _, ok := p.comparisonTruth(scope, op, nil); !ok {
					return false
				}
				typ = op.Result
				comparisons[len(frame.Parameters)+1] = op
			} else if !ordered(*frame, r) {
				return false
			}
			if !bindLoopName(frame, base, local.Name, typ) {
				return false
			}
		}
		return true
	}
	fn.Parameters = slices.Clone(fn.Parameters)
	if !bindings(&fn, l.Prefix, true) || guard != len(l.Guards) || prev >= l.Origin.Start {
		return false
	}
	comparisons = nil
	*outer = fn
	owner, prev = l.Origin, l.Origin.Start
	for i, r := range l.Initial {
		if l.slotType(i, 0) != fn.Result {
			if fn.Generic || !owner.contains(r.Origin) || r.Origin.Start <= prev || !p.validReservation(fn, scope, r) {
				return false
			}
			prev = r.Origin.End
		} else if !ordered(fn, r) {
			return false
		}
	}
	frame, ok := l.frame(fn)
	if !ok || !condition(frame, l.Condition, l.Truth) {
		return false
	}
	if allowIndex && l.indexRead() != nil {
		origins = l.operandOrigins(len(frame.Parameters))
	}
	if !bindings(&frame, l.Locals, false) {
		return false
	}
	step = true
	for i, r := range l.Step {
		if typ := l.slotType(i, 0); typ != fn.Result {
			if !owner.contains(r.Origin) || r.Origin.Start <= prev || len(r.Operations) == 0 {
				return false
			}
			if r.Operations[0].Shift != nil {
				if !shift(frame, r) || !p.sameArrayShape(r.Operations[len(r.Operations)-1].Result, typ) {
					return false
				}
				finished = true
			} else {
				op := r.Operations[0]
				if len(op.Uses) == 1 && origins[op.Uses[0].Parameter].shift != 0 {
					if finished || origins[op.Uses[0].Parameter].shift != shifted || !p.sameArrayShape(op.Result, typ) {
						return false
					}
					finished = true
					typ = op.Result
					carry = op.Uses[0]
				}
				if !validArrayCarry(frame, r, typ) {
					return false
				}
			}
			prev = r.Origin.End
		} else if !ordered(frame, r) {
			return false
		}
	}
	operands, parameters := l.stageReads()
	return prev < l.Origin.End && (sourceSlot == 0 || consumers == 1) && shifted == len(l.shifts) && (shifted == 0 || finished) &&
		len(bindingsLeft) == 0 && carry == l.updateCarry &&
		slices.Equal(l.operands, operands) && slices.Equal(l.parameters, parameters)
}

// A terminal loop returns a scalar. An ordinal assignment may instead
// discard all but the selected result, which is read by the final expression.
func loopExpression(decl *ast.FunctionDeclaration) (*ast.ForExpression, *ast.OrdinalAssignmentLHS) {
	if decl == nil || decl.Body == nil || decl.Body.Body == nil {
		return nil, nil
	}
	block := decl.Body.Body
	if n, ok := block.Expression.(*ast.ForExpression); ok {
		return n, nil
	}
	if len(block.Statements) == 0 {
		return nil, nil
	}
	return loopAssignment(block.Statements[len(block.Statements)-1])
}

// A named final construction has the same pair of statements as an
// intermediate stage. Leave both for the shared stage scan.
func namedLoopTerminal(decl *ast.FunctionDeclaration) bool {
	if decl == nil || decl.Body == nil || decl.Body.Body == nil {
		return false
	}
	block := decl.Body.Body
	n := len(block.Statements)
	if n < 2 || nilBodyNode(block.Expression) {
		return false
	}
	_, rhs := immutableBinding(block.Statements[n-1])
	_, ctor := rhs.(*ast.TypeConstructorCall)
	return ctor
}

func loopAssignment(stmt ast.Statement) (*ast.ForExpression, *ast.OrdinalAssignmentLHS) {
	bind, ok := stmt.(*ast.Assignment)
	if !ok || bind == nil || bind.Mut {
		return nil, nil
	}
	projection, _ := bind.Left.(*ast.OrdinalAssignmentLHS)
	if projection == nil || projection.RestOperator != nil {
		return nil, nil
	}
	n, _ := bind.Right.(*ast.ForExpression)
	return n, projection
}

func loopProjection(fn Function, lhs *ast.OrdinalAssignmentLHS, expr ast.Expression, intermediate bool) int {
	if nilBodyNode(expr) {
		return -1
	}
	name := parsedBareName(expr)
	if name == "" || name == "_" || namedParameterIndex(fn.Parameters, name) >= 0 {
		return -1
	}
	slot := -1
	for i, id := range lhs.Identifiers {
		if id == nil {
			return -1
		}
		if id.Name == "_" {
			continue
		}
		if intermediate && name != id.Name {
			continue
		}
		if name != id.Name || slot >= 0 {
			return -1
		}
		slot = i
	}
	return slot
}

// A failed probe may contribute diagnostics, never calls or constructors.
// Return true when this pass owns the body so the flat collector cannot
// publish an unrelated prefix or diagnose the projection a second time.
func (p *IndexedProgram) checkLoopBody(body parsedCallBody) bool {
	return p.tryLoopBody(body, nil)
}

// Only independent proofs survive the indexed probe. Replay them at the
// original expressions, not after sibling or deferred call diagnostics.
type loopReplay struct {
	origins       loopOrigins // current recording frame only
	recording     bool
	checkedExit   map[*ast.ForExpression]bool
	shiftMismatch map[ast.Expression]ast.Expression // failing subexpression; nil: already checked
	updateTypes   map[Span]loopUpdateType           // proven local definitions, never speculative operations
	stepTypes     map[ast.Expression]TypeID         // checked inline updates, without their guarded frame
}

type loopSyntax struct {
	n          *ast.ForExpression
	projection *ast.OrdinalAssignmentLHS
	bind       *ast.Assignment
	exit       ast.Expression
	exitBind   *ast.Assignment
	binding    LoopOutput
	assignment *ast.Assignment
	condition  ast.Expression
	step       *ast.StepExpression
	in         *ast.ForInHeader
	lhs        *ast.OrdinalAssignmentLHS
	initial    []ast.Expression
	ordinal    bool
}

func (s *loopSyntax) initialized() bool {
	n := s.n
	if n == nil || n.Block == nil {
		return false
	}
	var init *ast.Initializer
	switch h := n.Header.(type) {
	case *ast.ForHeader:
		if h != nil {
			init, s.condition, s.step = h.Initializer, h.Condition, h.StepExpr
		}
	case *ast.ForInHeader:
		if h != nil {
			init, s.in, s.step = h.Initializer, h, h.StepExpr
		}
	}
	if init == nil || init.Assignment == nil {
		return false
	}
	a := init.Assignment
	lhs, _ := a.Left.(*ast.OrdinalAssignmentLHS)
	if nilBodyNode(a.Left) || nilBodyNode(a.Right) {
		return false
	}
	// Recognition owns the whole assignment, even when there is no
	// positional mapping from the RHS to the carried names. Discards
	// have a position but fail the executable frame check.
	s.assignment, s.lhs = a, lhs
	if lhs != nil && len(lhs.Identifiers) != 0 {
		s.initial, s.ordinal = ordinalValues(a, lhs, true)
	}
	return n.Source != nil && !nilBodyNode(s.condition)
}

func (p *IndexedProgram) tryLoopBody(body parsedCallBody, replay *loopReplay) bool {
	n, projection := loopExpression(body.declaration)
	if body.declaration == nil || body.declaration.Body == nil || body.declaration.Body.Body == nil {
		return false
	}
	block := body.declaration.Body.Body
	prefix := block.Statements
	terminal := n == nil
	if terminal && !namedLoopTerminal(body.declaration) {
		return false
	}
	fn := p.Functions[body.index]
	parent, _ := p.findScope(body.declScope)
	integer, hasText, visible := p.loopInteger(fn, body.callScope)
	// An initialized integer loop may have a non-integer terminal value.
	// Check that exit privately without extending the executable loop ABI.
	diagnosticOnly := false
	if !visible && projection != nil && !fn.ResultPending {
		if t, ok := p.findType(fn.Result); ok && t.Kind == TypeNominal {
			frame := fn
			frame.Result, _ = p.ResolveTypeName(body.callScope, "Int")
			integer, hasText, visible = p.loopInteger(frame, body.callScope)
			diagnosticOnly = visible
		}
	}
	if !parent.Initial || !visible || fn.Generic || fn.Cast || fn.Any || fn.Effect != EffectPure {
		return false
	}
	var stages []loopSyntax
	if !terminal {
		last := loopSyntax{n: n, projection: projection, exit: block.Expression}
		if projection != nil {
			last.bind = prefix[len(prefix)-1].(*ast.Assignment)
			prefix = prefix[:len(prefix)-1]
		}
		stages = append(stages, last)
	}
	for !diagnosticOnly && integer != fn.Result && len(prefix) >= 2 {
		i := len(prefix) - 2
		loop, lhs := loopAssignment(prefix[i])
		id, rhs := immutableBinding(prefix[i+1])
		if loop == nil || id == nil {
			break
		}
		stages = append(stages, loopSyntax{
			n: loop, projection: lhs, bind: prefix[i].(*ast.Assignment),
			exit: rhs, exitBind: prefix[i+1].(*ast.Assignment),
			binding: LoopOutput{Name: id.Name, Definition: parsedFunctionOriginNode(id, p.SourceFiles).Primary},
		})
		prefix = prefix[:i]
	}
	if len(stages) == 0 {
		return false
	}
	n = stages[0].n
	var root *CheckedLoop
	for i := range stages {
		s := &stages[i]
		// A recognized chain owns its prefix and all later stages even
		// when an unsupported header cannot supply a carried frame.
		if !s.initialized() && len(stages) == 1 {
			return false
		}
		l := &CheckedLoop{owner: fn.ID, scope: body.callScope, Integer: integer, ReturnType: fn.Result, Origin: parsedFunctionOriginNode(s.n, p.SourceFiles).Primary, Next: root}
		if root != nil {
			l.nextOrigin = root.Origin
		} else if terminal {
			l.nextOrigin = parsedFunctionOriginNode(block.Expression, p.SourceFiles).Primary
			l.Terminal = &CheckedRegion{Origin: l.nextOrigin}
		}
		root = l
	}
	slices.Reverse(stages)
	before := len(p.Diagnostics)
	trial := p.guardProbe()
	var tail, resolution, terminalResolution []Diagnostic
	var indexCandidate, checkedTail bool
	reject := func() bool {
		// The source and payload types are speculative until the entire loop
		// validates. Discard their diagnostics too: only the ordinary traversal
		// can recover the original call sites and diagnostic order.
		if indexCandidate {
			// Recovery cannot lower a projected argument without the loop frame.
			// Preserve the exit proof independently of diagnostic timing: call
			// resolution is deferred and shift operands may fail only on replay.
			replay.recording = false
			return p.tryLoopBody(body, replay)
		}
		p.Diagnostics = append(trial.Diagnostics, tail...)
		p.Diagnostics = append(p.Diagnostics, resolution...)
		p.Diagnostics = append(p.Diagnostics, terminalResolution...)
		// A proven exit belongs to this replay even without a prefix or diagnostics.
		return checkedTail || len(stages) > 1 || len(prefix) != 0 || len(p.Diagnostics) != before || (replay != nil && replay.checkedExit[n])
	}
	l := root

	outer := fn
	outer.Result = integer
	allowIndex := !diagnosticOnly && replay == nil && len(fn.Parameters) > 0 && p.indexResult(outer) && loopIndexSourceMatches(body.declaration, hasText)
	outer.Parameters = slices.Clone(fn.Parameters)
	trial.ensureStorageConstructor(integer)
	reads := bodyReads{p: &trial, fn: &outer, scope: l.scope, env: templateEnvironment{}, operands: operandResults{}, complete: true, moduleNames: body.moduleNames, resolution: &resolution}
	declared := localBindings{}
	reads.integerBinder = body.integerBinder
	var ok bool
	prefixReads := reads
	if !fn.Generic {
		prefixReads.comparisons = loopComparisons{}
	}
	l.Prefix, ok = prefixReads.loopBindings(prefix, before, declared, l, true, allowIndex, nil)
	indexCandidate = allowIndex && (hasText || l.indexSource() >= 0)
	if indexCandidate {
		replay = &loopReplay{recording: true, shiftMismatch: make(map[ast.Expression]ast.Expression), checkedExit: make(map[*ast.ForExpression]bool), updateTypes: make(map[Span]loopUpdateType)}
	}
	reads.integerBinder = ""
	complete := ok
	for _, s := range stages {
		n, projection, bind := s.n, s.projection, s.bind

		// The RHS sees only the preceding frame. Its slots supply the types
		// for writes, independently of whether the whole stage can execute.
		stageOK := reads.checkLoopStage(s, l, body.declaration, before, indexCandidate, replay)
		ok = true

		// Check an unsupported terminal expression in the outer frame without
		// carried names or step locals. Only its diagnostics survive,
		// and they follow those of the loop in source order.
		var projected map[string]int // first occurrence: zero for rejected writes, one-based slot otherwise
		if projection != nil {
			projected = make(map[string]int)
			if integer != fn.Result && indexCandidate {
				trial.loopConstruction(fn, l, projection, s.exit)
				if c := l.Construction; c != nil {
					c.Binding, c.binding = s.binding, s.binding
				}
			} else {
				trial.checkLoopProjection(fn, l, projection, s.exit)
			}
			terminal := reads
			terminal.env = maps.Clone(reads.env)
			// Assignment permission comes from the preceding declaration, not
			// from whether the final expression selects a single result slot.
			for i, id := range projection.Identifiers {
				if id == nil || id.Name == "_" {
					continue
				}
				old, seen := declared[id.Name]
				if seen {
					ok = false
					if _, repeated := projected[id.Name]; repeated || !canReassign(old.mutable, bind) {
						at := parsedFunctionOriginNode(id, p.SourceFiles)
						tail = append(tail, parsedCallDiagnostic(at, "BODY_DUPLICATE_BINDING", "duplicate local binding "+id.Name))
						continue
					}
					if !reads.canReplaceLoopValue(id.Name, l.slotType(i, 0)) {
						projected[id.Name] = 0
						continue
					}
				} else {
					declared[id.Name] = localBinding{}
				}
				projected[id.Name] = i + 1
				value := localTemplate{owner: fn.ID, diagnosed: s.ordinal && i >= len(s.initial)}
				if stageOK && s.exitBind == nil && (diagnosticOnly || fn.Result == integer) && l.slotType(i, 0) == integer {
					value.computed = integer
				}
				terminal.env[id.Name] = value
			}
			if replay != nil && replay.checkedExit[n] {
				ok = false // diagnostic replay only
			} else if diagnosticOnly || l.Result < 0 || len(projection.Identifiers) < 2 {
				probe := trial.guardProbe()
				terminal.p, terminal.operands = &probe, operandResults{}
				terminal.resolution = &terminalResolution
				if s.exitBind != nil {
					terminal.loopBindingRegion(s.exit)
				} else {
					// Keep the operand frame for literal and read collection.
					// Only the final constraint comes from the declaration.
					exit := s.exit
					if ret, ok := exit.(*ast.ReturnExpression); ok && ret != nil {
						exit = ret.Expression
					}
					terminal.bindingRHS = exit
					terminal.checkRegion(exit, nil, fn.Result, &checkedTail)
				}
				tail = append(tail, probe.Diagnostics[len(trial.Diagnostics):]...)
				ok = false
			}
		}
		complete = complete && stageOK && ok
		l.operands, l.parameters = l.stageReads()
		if indexCandidate && l.Construction != nil {
			// A failed dependency can block a later index read without
			// invalidating that stage's own reservation and construction.
			replay.checkedExit[n] = projected[l.Construction.Name] == l.Result+1 &&
				(len(stages) > 1 || l.indexRead() != nil) && trial.validLoopExit(fn, l)
		}
		if s.exitBind == nil {
			break
		}
		trial.Diagnostics = append(trial.Diagnostics, tail...)
		tail = nil
		resolution = append(resolution, terminalResolution...)
		terminalResolution = nil
		// Projection types belong to the initializer, not the construction
		// plan. Rebuild the private frame from this trial's own evidence,
		// even on ordinary replay where no construction plan exists.
		bindOutput := func(name string, typ TypeID) {
			// A compatible replacement already has a typed diagnostic slot.
			if !typ.Valid() || !declared[name].mutable && !bindLoopName(&outer, 0, name, typ) {
				complete = false
				reads.env[name] = localTemplate{owner: fn.ID, diagnosed: !typ.Valid()}
				return
			}
			reads.env[name] = localTemplate{owner: fn.ID, computed: typ}
		}
		for i, id := range projection.Identifiers {
			if id != nil && projected[id.Name] == i+1 {
				bindOutput(id.Name, l.slotType(i, 0))
			}
		}
		// Reassignment is diagnostic-only. A denied or failed replacement
		// leaves the previous value and its declaration permission intact.
		write := declared.planWrite(s.exitBind, Function{})
		if write.seen {
			complete = false
		}
		if !write.allowed() {
			trial.reportRejectedWrite(write)
		} else {
			declared[write.name] = write.old
			if replay != nil && replay.checkedExit[n] && (!write.seen || reads.canReplaceLoopValue(write.name, fn.Result)) {
				bindOutput(write.name, fn.Result)
			} else if !write.seen {
				reads.env[write.name] = localTemplate{owner: fn.ID, diagnosed: true}
				complete = false
			}
		}
		if l.Terminal != nil {
			outer.Result = fn.Result
			outer.loop = root
			supported := reads.loopTerminal(l, block.Expression, prefixReads.comparisons)
			complete = complete && supported
		}
		l = l.Next
	}
	if !complete || len(trial.Diagnostics) != before || len(resolution) != 0 || len(tail) != 0 {
		return reject()
	}
	// A complete body can establish non-use without replaying its reads
	// in a frame that lacks the checked interstage values.
	if !root.stageUses(len(fn.Parameters)+len(root.Prefix), &trial.Diagnostics) {
		p.Diagnostics = trial.Diagnostics
		return true
	}
	fn.loop = root
	if !trial.validLoopBody(fn) {
		return reject()
	}
	trial.Functions[body.index] = fn
	p.publishProbe(trial)
	return true
}

// Each stage gets a private view of the preceding outer bindings. Stage
// eligibility never gates checking of independent siblings.
func (reads bodyReads) checkLoopStage(s loopSyntax, l *CheckedLoop, decl *ast.FunctionDeclaration, before int, indexCandidate bool, replay *loopReplay) bool {
	n, projection := s.n, s.projection
	lhs, initial := s.lhs, s.initial
	trial, outer := reads.p, *reads.fn
	shapeError := func(at ast.Node) bool {
		origin := parsedFunctionOriginNode(at, trial.SourceFiles)
		if !origin.Valid() || origin.Primary.Start >= origin.Primary.End {
			origin = Origin{Primary: l.Origin}
		}
		trial.Diagnostics = append(trial.Diagnostics, parsedCallDiagnostic(origin, "BODY_LOOP_SHAPE", "loop bindings, initializer, step and projection must agree in shape"))
		return false
	}
	if n.Block == nil {
		return false
	}
	ok := n.Source != nil && !nilBodyNode(s.condition)
	reads.env = maps.Clone(reads.env)
	matched := s.ordinal && len(initial) == len(lhs.Identifiers)
	if s.ordinal && !matched {
		ok = shapeError(lhs)
	}
	if s.assignment != nil {
		moduleAssignmentNames(s.assignment, func(name string, _ ast.Node) {
			l.names = append(l.names, name)
		})
	}
	if projection == nil {
		if len(initial) != 1 {
			ok = false
		}
	} else {
		// One binding may hold an entire tuple. Only compare arities
		// when both sides explicitly destructure the carried value.
		if len(projection.Identifiers) < 2 || len(initial) < 2 {
			ok = false
		} else if matched && len(projection.Identifiers) != len(initial) {
			ok = shapeError(projection)
		}
	}
	// Eligibility controls publication, not diagnostic traversal. Keep
	// checking independent operands in the same disposable lexical frame.
	executable := ok && s.ordinal
	if s.ordinal {
		l.Initial, ok = reads.loopSlots(initial, 0, decl, nil, nil)
		executable = executable && ok
	} else if s.assignment != nil {
		// Check the whole RHS in the outer scope. Neither its width nor
		// the types of individual bindings have been established.
		reads.loopBindingRegion(s.assignment.Right)
	}
	frame, ok := l.frame(outer)
	executable = executable && ok
	reads.fn = &frame
	for _, param := range frame.Parameters[len(outer.Parameters):] {
		if param.Name != "" {
			reads.env[param.Name] = localTemplate{owner: outer.ID, computed: param.Type, diagnosed: !param.Type.Valid()}
		}
	}
	if !nilBodyNode(s.condition) {
		l.Condition, l.Truth, ok = reads.loopCondition(s.condition)
		executable = executable && ok
	}
	if h := s.in; h != nil {
		// The iterable is checked before its bindings enter scope. There
		// is no executable iteration protocol or inferred element type here.
		if h.Iterable != nil && !nilBodyNode(h.Iterable.Expression) {
			reads.loopBindingRegion(h.Iterable.Expression)
		}
		moduleAssignmentNames(&ast.Assignment{Left: h.LoopVar}, func(name string, _ ast.Node) {
			if name != "_" {
				reads.env[name] = localTemplate{owner: outer.ID, diagnosed: true}
			}
		})
	}
	l.Locals, ok = reads.loopBindings(n.Block.Statements, before, localBindings{}, l, false, indexCandidate, replay)
	executable = executable && ok

	step := n.Block.Expression
	if s.step != nil {
		// Only an empty block can execute a header step. An unsupported
		// body still owns its final expression and the header operand.
		if step != nil || len(n.Block.Statements) != 0 {
			executable = false
			if !nilBodyNode(step) {
				reads.loopRegions([]ast.Expression{step}, 0)
			}
		}
		step = s.step.Expression
	}
	if nilBodyNode(step) {
		return false
	}

	if t, isTuple := step.(*ast.TupleLiteral); isTuple && t != nil && (t.Labeled || !s.ordinal || len(initial) == 1 || len(t.Members) != len(initial)) {
		// Check the same operands without imposing a target type. A bad
		// initializer already accounts for a disagreement in width.
		var values []ast.Expression
		for _, member := range t.Members {
			if member != nil {
				values = append(values, member.Value)
			}
		}
		reads.loopSlots(values, 0, nil, l, replay)
		if matched && !t.Labeled {
			shapeError(step)
		}
		return false
	}
	if !s.ordinal {
		reads.loopRegions([]ast.Expression{step}, 0)
		return false
	}
	next, ok := ordinalValues(&ast.Assignment{Right: step}, lhs, true)
	if ok {
		l.Step, ok = reads.loopSlots(next, 1, nil, l, replay)
	} else if len(initial) > 1 {
		// A single expression may return a tuple. Probe without demanding
		// Int; only a successfully checked scalar proves a shape error.
		prior := len(trial.Diagnostics)
		if _, scalar := reads.loopRegions([]ast.Expression{step}, len(initial)); matched && scalar && len(trial.Diagnostics) == prior {
			return shapeError(step)
		}
	}
	return executable && ok
}

// Keep the source assignment paired with its lowered RHS. A rejected
// write still checks that RHS, but cannot change the preceding binding.
type bindingProbe struct {
	write    localWrite
	result   TypeID
	reported bool
}

func (r bodyReads) checkLoopWrite(write localWrite) (CheckedRegion, bool, bool, TypeID) {
	rhs := write.bind.Right
	if _, comparison := rhs.(*ast.RelationalComparison); comparison {
		rhs = (runtimeOperators{r.p, r.fn, r.env, r.scope}).initializer(write.bind)
	}
	r.binding = &bindingProbe{write: write, result: r.env[parsedBareName(rhs)].computed}
	value, supported, failed := r.loopBindingRegion(rhs)

	if !write.allowed() && !r.binding.reported {
		r.p.reportRejectedWrite(write)
	}
	return value, supported, failed, r.binding.result
}

// All loop bindings, including denied writes, check the same operand forms.
// Keep constructor recognition local to the root of this one RHS.
func (r bodyReads) loopBindingRegion(rhs ast.Expression) (value CheckedRegion, supported, failed bool) {
	start := len(r.p.Diagnostics)
	deferred := len(*r.resolution)
	r.failedRead = &failed
	r.bindingRHS = rhs
	values, ok := r.loopRegions([]ast.Expression{rhs}, 0)
	if ok {
		value = values[0]
	}
	return value, ok, failed || len(r.p.Diagnostics) != start || len(*r.resolution) != deferred
}

// Probe all tuple members before installing any names. A bad member does
// not poison a sibling whose position is known independently.
func (r bodyReads) loopBreakout(bind *ast.Assignment, write localWrite, declared localBindings) bool {
	lhs, _ := bind.Left.(*ast.OrdinalAssignmentLHS)
	tuple, _ := bind.Right.(*ast.TupleLiteral)
	var failed []bool
	if lhs != nil && lhs.RestOperator == nil && tuple != nil && !tuple.Labeled && len(lhs.Identifiers) == len(tuple.Members) {
		failed = make([]bool, len(tuple.Members))
		for i, member := range tuple.Members {
			if member != nil {
				_, _, failed[i] = r.loopBindingRegion(member.Value)
			}
		}
	} else {
		_, _, bad := r.loopBindingRegion(bind.Right)
		if lhs != nil && bad {
			for range lhs.Identifiers {
				failed = append(failed, true)
			}
		}
	}
	if slices.Contains(failed, true) {
		// No templates can be installed. Do not fold the same members
		// again or overwrite a previous binding with a failed write.
		for i, id := range lhs.Identifiers {
			if id == nil || id.Name == "_" {
				continue
			}
			if _, seen := declared[id.Name]; !seen {
				r.env[id.Name] = localTemplate{owner: r.fn.ID, diagnosed: failed[i]}
				declared[id.Name] = localBinding{mutable: bind.Mut}
			}
		}
		return true
	}
	declared.maskBreakout(bind)
	return r.env.after(r.p, bind, *r.fn, write) != nil
}

// A replacement requires positive evidence on both sides. In particular,
// a failed declaration reserves its name but supplies no type to replace.
func (r bodyReads) canReplaceLoopValue(name string, typ TypeID) bool {
	old := r.env[name]
	return !old.diagnosed && typ.Valid() && old.computed == typ
}

// Mutable locals are never templates. Retain the checked RHS type for
// diagnostics only; the loop's requested integer type is not evidence.
func (r bodyReads) loopDeclarationType(rhs ast.Expression, result TypeID, folded CallArgument) TypeID {
	if result.Valid() {
		return result
	}
	if name := parsedBareName(rhs); name != "" {
		if local, ok := r.env[name]; ok {
			if local.folded != nil {
				folded = *local.folded
			}
			rhs = local.Initializer
		} else if i := namedParameterIndex(r.fn.Parameters, name); i >= 0 {
			return r.fn.Parameters[i].Type
		}
	}
	if !folded.Literal.Valid() {
		switch rhs.(type) {
		case *ast.StringLiteral, *ast.IntegerLiteral, *ast.FloatLiteral, *ast.UnaryExpression:
			folded, _ = r.p.parsedCallArgumentFromExpression(r.scope, r.fn.Origin, rhs, r.fn.ID)
		default:
			return 0
		}
	}
	typ, ok := r.p.defaultLiteralType(r.scope, folded)
	if !ok {
		return 0
	}
	if folded.Literal == LiteralString {
		if r.p.IntrinsicStorage(typ) != StorageBytes {
			return 0
		}
	} else if _, _, ok := r.p.literalConstructor(r.scope, typ, folded); !ok {
		return 0
	}
	return typ
}

// Extend only the private region frame. Each RHS sees the preceding bindings.
func (r bodyReads) loopBindings(stmts []ast.Statement, before int, declared localBindings, stage *CheckedLoop, prefix, allowIndex bool, replay *loopReplay) ([]CheckedLoopLocal, bool) {
	var locals []CheckedLoopLocal
	base := len(r.fn.Parameters)
	var origins loopOrigins
	var pendingSource string
	if replay != nil {
		if allowIndex && replay.recording {
			origins = stage.operandOrigins(base)
			if i := stage.indexSource(); i >= 0 {
				pendingSource = stage.Prefix[i].Name
			}
		}
		replay.origins = origins
	}
	complete := true
	for _, stmt := range stmts {
		// Leave if/else to loopBindingRegion: checkArms skips its condition.
		if n, ok := stmt.(*ast.IfExpression); ok && prefix && stage.ReturnType != stage.Integer && scalarGuardSyntax(n) && !n.HasElse {
			path, ret := arrayGuardReturn(n)
			logical, operands := comparisonOperands(n.Conditions[0])
			comparisons := len(operands) > 0
			for _, operand := range operands {
				_, ok := operand.(*ast.RelationalComparison)
				comparisons = comparisons && ok
			}
			if !comparisons || len(path) != 1 || ret == nil || len(n.Blocks[0].Body.Statements) != 0 {
				r.checkArms(n, checkedPredicates{})
				complete = false
				continue
			}
			condition, truth, valid := r.loopCondition(operands[0])
			var right *CheckedRegion
			if len(operands) == 2 {
				rhs, plan, ok := r.loopCondition(operands[1])
				valid = valid && ok && plan == truth
				right = &rhs
			}
			s, _ := ret.Expression.(*ast.StringLiteral)
			if s == nil {
				r.checkArm(n.Blocks[0].Body)
				complete = false
				continue
			}
			if !valid || !allowIndex {
				complete = false
				continue
			}
			site := parsedFunctionOriginNode(n, r.p.SourceFiles).Primary
			stage.guardSites = append(stage.guardSites, site)
			stage.Guards = append(stage.Guards, CheckedLoopGuard{
				After: len(locals), Origin: site, GuardReturn: parsedFunctionOriginNode(ret, r.p.SourceFiles).Primary,
				Logical: logical, logicalSource: logical, Right: right,
				Condition: condition, Truth: truth, True: r.p.stringReturn(s, stage.ReturnType), literal: s.Value,
			})
			continue
		}
		write := declared.planWrite(stmt, Function{})
		if !write.allowed() {
			// A duplicate update still checks its RHS against the old frame.
			// Never install its result, even as a diagnostic binding.
			rhs := write.bind.Right
			if replay != nil && replay.origins != nil {
				probe := CheckedLoop{}
				if _, ok := r.localLoopShift(loopShiftChain(rhs), &probe, replay); ok {
					replay.shiftMismatch[rhs] = nil
				}
			}
			if replay != nil && r.replayLoopShift(rhs, replay) {
				r.p.reportRejectedWrite(write)
				continue
			}
			r.checkLoopWrite(write)
			continue
		}
		if write.name == "" {
			complete = false
			switch node := stmt.(type) {
			case *ast.Assignment:
				if !r.loopBreakout(node, write, declared) {
					return locals, false
				}
			case ast.Expression:
				r.loopBindingRegion(node)
			}
			continue
		}
		rhs := write.bind.Right

		_, nested := rhs.(*ast.SwitchExpression)
		// Keep checking later bindings against the original frame even when
		// an unsupported local prevents execution. A template need not fit Int.
		argument, folded := r.p.foldInteger(write.bind.Right, r.env)
		var value CheckedRegion
		var supported, failed bool
		var result TypeID
		literal := folded || signedInteger(rhs)
		typ := r.fn.Result
		var op BodyOperation
		var indexed bool
		if allowIndex && !write.seen {
			op, indexed = r.loopIndexValue(stmt, stage, base, prefix, origins)
		}
		id, _ := immutableBinding(stmt)
		var updateBinding bool
		if indexed {
			typ = op.Result
			value, supported = CheckedRegion{Origin: op.Origin, Operations: []BodyOperation{op}}, true
		} else if replay != nil && !write.seen && id != nil {
			site := parsedFunctionOriginNode(id, r.p.SourceFiles).Primary
			if t, known := replay.updateTypes[site]; !replay.recording && known {
				// Bind the proven type for subsequent reads, but no operation
				// from the discarded frame may enter an executable loop.
				typ, supported, complete = t.typ, true, false
			} else if r.replayLoopShift(rhs, replay) {
				failed = true
			} else if replay.origins != nil {
				// Replacing the indexed source is not a transparent operand
				// alias. Leave it to ordinary binding and recovery.
				if id.Name != pendingSource {
					value, supported = r.loopUpdateAlias(rhs, replay.origins)
				}
				if !supported {
					value, supported = r.localLoopShift(loopShiftChain(rhs), stage, replay)
				}
				if supported {
					typ = value.Operations[len(value.Operations)-1].Result
					updateBinding = true
				}
			}
		}
		if !supported && !failed && !literal {
			value, supported, failed, result = r.checkLoopWrite(write)
			// Only the open binder may supply a specialized constructor.
			// After substitution a(0) and Int(0) select the same provider.
			if prefix && r.integerBinder != "" && supported && len(value.Operations) == 1 {
				if call, ok := r.p.findCall(value.Operations[0].Call); ok && call.Name == "new" {
					n, _ := rhs.(*ast.FunctionCall)
					_, shadowed := r.env[r.integerBinder]
					supported = !shadowed && n != nil && n.ParameterTypes == nil && parsedConstructorBinder(n.Function) == r.integerBinder
				}
			}
		}
		declared[write.name] = localBinding{mutable: write.bind.Mut || write.old.mutable}
		if failed {
			if !write.seen {
				r.env[write.name] = localTemplate{owner: r.fn.ID, diagnosed: true}
			}
			complete = complete && len(r.p.Diagnostics) > before
			continue
		}
		if prefix && declared[write.name].mutable {
			complete = false
			if !write.seen {
				t := r.loopDeclarationType(rhs, result, argument)
				bound := t.Valid() && bindLoopName(r.fn, base, write.name, t)
				r.env[write.name] = localTemplate{owner: r.fn.ID, computed: t, diagnosed: !bound}
			}
			continue
		}
		if id == nil || write.seen || nested || literal {
			complete = false
			r.env = r.env.after(r.p, stmt, *r.fn, write)
			continue
		}
		_, comparison := rhs.(*ast.RelationalComparison)
		if supported && comparison && r.comparisons != nil {
			supported = len(value.Operations) == 1
			if supported {
				typ = value.Operations[0].Result
				_, supported = r.p.comparisonTruth(r.scope, value.Operations[0], nil)
			}
		}
		// A resolved result can inform later diagnostics without becoming
		// an executable Int slot. Preserve that fact through local aliases.
		if !supported || !bindLoopName(r.fn, base, id.Name, typ) {
			complete = false
			// Ordinary replay lacks the indexed literal operation, but its
			// checked default type is still available to mutable aliases.
			if _, text := rhs.(*ast.StringLiteral); prefix && text {
				result = r.loopDeclarationType(rhs, result, argument)
			}
			r.env[id.Name] = localTemplate{owner: r.fn.ID, computed: result}
			continue
		}
		r.env[id.Name] = localTemplate{owner: r.fn.ID, computed: typ}
		site := parsedFunctionOriginNode(id, r.p.SourceFiles).Primary
		if op.Index != nil && origins != nil {
			pendingSource = ""
			origins[len(r.fn.Parameters)] = loopSlotOrigin{payload: true}
		}
		if updateBinding {
			binding := loopUpdateBinding{name: id.Name, definition: site}
			if value.carryName != "" {
				binding.source = value.Operations[0].Uses[0]
			}
			stage.updateBindings = append(stage.updateBindings, binding)
			slot := len(r.fn.Parameters)
			replay.origins.bind(slot, len(stage.shifts), binding.source)
			replay.updateTypes[site] = loopUpdateType{typ: typ, updated: replay.origins[slot].shift != 0}
		}
		if comparison && r.comparisons != nil {
			r.comparisons[len(r.fn.Parameters)] = value.Operations[0]
		}
		text, literalSite := op.loopLiteral()
		locals = append(locals, CheckedLoopLocal{
			Name: id.Name, Definition: site,
			Value: value, literal: text, literalSite: literalSite,
		})
	}
	return locals, complete
}

func (l *CheckedLoop) indexSource() int {
	return slices.IndexFunc(l.Prefix, func(local CheckedLoopLocal) bool {
		return len(local.Value.Operations) == 1 && local.Value.Operations[0].StringLiteral != nil
	})
}

func (l *CheckedLoop) indexRead() *CheckedIndex {
	read, _ := l.indexLocal()
	return read
}

func (l *CheckedLoop) indexLocal() (*CheckedIndex, int) {
	for i, local := range l.Locals {
		if ops := local.Value.Operations; len(ops) == 1 && ops[0].Index != nil {
			return ops[0].Index, i
		}
	}
	return nil, -1
}

// Without a literal prefix, resolve the collection by name.
func (r bodyReads) loopIndexValue(stmt ast.Statement, loop *CheckedLoop, base int, prefix bool, origins loopOrigins) (BodyOperation, bool) {
	key := len(r.fn.Parameters)
	_, rhs := immutableBinding(stmt)
	var slot int
	if prefix {
		if _, ok := rhs.(*ast.StringLiteral); !ok || r.fn.Generic {
			return BodyOperation{}, false
		}
	} else {
		if _, ok := rhs.(*ast.LogicalOrExpression); !ok {
			return BodyOperation{}, false
		}
		key = origins.keySlot(base, key)
		if key <= base {
			return BodyOperation{}, false
		}
		if i := loop.indexSource(); i >= 0 {
			slot = base - len(loop.names) - len(loop.Prefix) + i + 1
		}
	}
	r.prefix = &CheckedBody{Owner: r.fn.ID, Scope: r.scope}
	result := r.fn.Result
	if !prefix {
		result = loop.ReturnType
	}
	if !r.appendIndexBinding(stmt, slot, key, result) {
		return BodyOperation{}, false
	}
	op := r.prefix.Operations[0]
	// CheckedLoopLocal owns the definition; the region contains only its RHS.
	op.Name, op.Definition = "", Span{}
	return op, true
}

func (r bodyReads) loopCondition(expr ast.Expression) (CheckedRegion, TruthPlan, bool) {
	if cmp, ok := expr.(*ast.RelationalComparison); ok && cmp != nil {
		invalid := false
		for _, e := range []ast.Expression{cmp.Left, cmp.Right} {
			switch {
			case nilBodyNode(e), r.invalid(e, nil):
				invalid = true
			case parsedBareName(e) == "" && !signedInteger(e):
				// Computed operands are not executable here yet. Walk them
				// for independent errors, even if the other operand failed.
				r.loopRegions([]ast.Expression{e}, 0)
				invalid = true
			}
		}
		if invalid {
			return CheckedRegion{}, TruthPlan{}, false
		}
	}
	first := len(r.p.Calls)
	op := r.p.comparison(*r.fn, &CheckedConditional{Scope: r.scope}, expr, nil)
	r.p.diagnoseCallSuffix(*r.fn, first, nil)
	if op == nil || !r.p.resolveBodyCall(op) {
		return CheckedRegion{}, TruthPlan{}, false
	}
	op.Plan.detachBodySources()
	truth, ok := r.p.comparisonTruth(r.scope, *op, nil)
	return CheckedRegion{Origin: op.Origin, Operations: []BodyOperation{*op}}, truth, ok
}

// Width is the number of carried slots expected from each expression.
// Zero checks the expression without imposing a step shape.
func (r bodyReads) loopRegions(values []ast.Expression, width int) ([]CheckedRegion, bool) {
	return r.loopSlots(values, width, nil, nil, nil)
}

// Initializers see the outer frame. All steps see the same old slots;
// only the projected slot must agree with the enclosing result.
func (r bodyReads) loopSlots(values []ast.Expression, width int, initial *ast.FunctionDeclaration, step *CheckedLoop, replay *loopReplay) ([]CheckedRegion, bool) {
	regions := make([]CheckedRegion, len(values))
	complete := true
	var builder *arrayBuilder
	for i, v := range values {
		if _, nested := v.(*ast.SwitchExpression); nested || nilBodyNode(v) {
			complete = false
			continue
		}
		if call, array := v.(*ast.ArrayFunctionCall); initial != nil && array {
			if builder == nil {
				if !indexBlockMatches(initial) {
					return nil, false
				}
				builder = &arrayBuilder{p: r.p, scope: r.scope, owner: *r.fn, cache: arrayConstructors{}, add: r.p.callBodyAllocator()}
			}
			var ok bool
			regions[i], ok = builder.loopReservation(call, r.env)
			complete = complete && ok
			continue
		}
		var mismatch func(TypeID) *Diagnostic
		var inline TypeID
		want := r.fn.Result
		if step != nil {
			want = step.slotType(i, 0)
			if chain := loopShiftChain(v); len(chain) != 0 && replay != nil {
				if r.replayLoopShift(v, replay) {
					continue
				}
				_, binary := v.(*ast.MulDivExpression)
				t, _ := r.p.findType(want)
				inline = replay.stepTypes[v]
				if replay.recording && replay.origins != nil {
					// Prove guarded operands before considering the destination.
					// Replay lacks the byte slot even for a single inline call.
					if value, found := r.localLoopShift(chain, step, replay); found {
						inline = value.Operations[len(value.Operations)-1].Result
						if width == 1 && r.p.sameArrayShape(inline, want) {
							regions[i] = value
							replay.shiftMismatch[v] = nil
							continue
						}
						if replay.stepTypes == nil {
							replay.stepTypes = make(map[ast.Expression]TypeID)
						}
						replay.stepTypes[v] = inline
					}
				}
				if inline.Valid() && width == 0 {
					// The enclosing tuple owns the width error, not this member.
					complete = false
					continue
				}
				if len(chain) == 1 && !inline.Valid() && replay.recording && (t.Kind == TypeArray || binary && (width == 0 || want != r.fn.Result)) {
					var ok bool
					if _, checked := replay.shiftMismatch[v]; !checked {
						regions[i], ok = r.loopShift(chain, want, replay, step)
					}
					complete = complete && ok && step.indexRead() != nil
					continue
				}
			}
		}
		if width > 0 && want.Valid() {
			at := parsedFunctionOriginNode(v, r.p.SourceFiles)
			mismatch = func(result TypeID) *Diagnostic {
				if width == 1 && result == want {
					return nil
				}
				if width > 1 {
					t, known := r.p.findType(result)
					if !known || t.Kind == TypeUnion || t.Kind == TypeTuple && len(t.Elements) == width {
						return nil
					}
				}
				d := parsedCallDiagnostic(at, "BODY_LOOP_SHAPE", "loop step must match the initializer type")
				return &d
			}
			if inline.Valid() {
				if d := mismatch(inline); d != nil {
					r.p.Diagnostics = append(r.p.Diagnostics, *d)
				}
				complete = false
				continue
			}
			if step != nil {
				b := CheckedBody{}
				u, bound := b.reference(*r.fn, parsedBareName(v), at.Primary)
				if bound && u.Name != "" && !r.failedName(u.Name) {
					actual := r.fn.Parameters[u.Parameter-1].Type
					// A named shift retains its provider's result identity. Only
					// that slot or its aliases may cross the boundary by shape.
					update := replay.updateSlot(step.Locals, len(r.fn.Parameters), u.Parameter, actual)
					if d := mismatch(actual); d != nil && !(update && r.p.sameArrayShape(actual, want)) {
						r.p.Diagnostics = append(r.p.Diagnostics, *d)
						continue
					}
					if actual != r.fn.Result {
						if update {
							step.updateCarry = u
						}
						regions[i] = arrayCarry(u, actual)
						continue
					}
				}
			}
		}
		if _, comparison := v.(*ast.RelationalComparison); comparison {
			before := len(r.p.Diagnostics)
			region, _, resolved := r.loopCondition(v)
			if resolved && mismatch != nil && len(r.p.Diagnostics) == before {
				if d := mismatch(region.Operations[0].Result); d != nil {
					r.p.Diagnostics = append(r.p.Diagnostics, *d)
				}
			}
			if len(r.p.Diagnostics) > before {
				continue
			}
			complete = false
			continue
		}
		var expected TypeID
		if initial != nil {
			expected = r.fn.Result
		}
		region, ok := r.checkRegion(v, mismatch, expected, nil)
		if !ok {
			complete = false
			continue
		}
		if step != nil && mismatch != nil && len(region.Operations) > 0 {
			if d := mismatch(region.Operations[len(region.Operations)-1].Result); d != nil {
				r.p.Diagnostics = append(r.p.Diagnostics, *d)
				continue
			}
		}
		regions[i] = region
	}
	return regions, complete
}

func (l *CheckedLoop) dump(out *strings.Builder) {
	seen := make(map[*CheckedLoop]bool)
	for ; l != nil; l = l.Next {
		if seen[l] {
			out.WriteString("  loop <cycle>\n")
			return
		}
		seen[l] = true
		l.dumpStage(out)
		if l.continues() {
			if l.Construction == nil {
				out.WriteString("  bind construction <missing>\n")
			} else {
				fmt.Fprintf(out, "  bind construction %+v\n", l.Construction.Binding)
			}
			if c := l.Branch; c != nil {
				fmt.Fprintf(out, "  terminal branch at=%v condition=%+v producer=%d truth=%+v\n", c.Origin, c.Condition, c.producer, c.Truth)
				dumpBodyOperations(out, c.True.Operations)
				dumpBodyOperations(out, c.False.Operations)
			}
			if r := l.Terminal; r != nil {
				fmt.Fprintf(out, "  terminal at=%v\n", r.Origin)
				dumpBodyOperations(out, r.Operations)
			}
		}
	}
}

func (l *CheckedLoop) dumpStage(out *strings.Builder) {
	fmt.Fprintf(out, "  loop owner=%d scope=%d at=%v names=%v result=%d truth=%d predicate=%d\n", l.owner, l.scope, l.Origin, l.names, l.Result, l.Truth.Mode, l.Truth.Predicate)
	for i, o := range l.Outputs {
		fmt.Fprintf(out, "    output slot=%d name=%s definition=%v use=%v\n", i, o.Name, o.Definition, o.Use)
	}
	if c := l.Construction; c != nil {
		fmt.Fprintf(out, "    construct integer=%d return=%d constructor=%d type=%s at=%v projection=%s definition=%v use=%v\n", l.Integer, l.ReturnType, c.Function, c.TypeName, c.Origin, c.Name, c.Definition, c.Use)
	}
	region := func(role string, r CheckedRegion) {
		fmt.Fprintf(out, "    %s at=%v constructor=%d\n", role, r.Origin, r.constructor)
		dumpBodyOperations(out, r.Operations)
	}
	guards := l.Guards
	for i := 0; i <= len(l.Prefix); i++ {
		for len(guards) > 0 && guards[0].After == i {
			g := guards[0]
			region(fmt.Sprintf("guard at=%v return=%v predicate=%d", g.Origin, g.GuardReturn, g.Truth.Predicate), g.Condition)
			if g.Right != nil {
				region("guard right "+g.Logical, *g.Right)
			}
			dumpBodyOperations(out, []BodyOperation{g.True})
			guards = guards[1:]
		}
		if i < len(l.Prefix) {
			local := l.Prefix[i]
			region(fmt.Sprintf("prefix %s definition=%v", local.Name, local.Definition), local.Value)
		}
	}
	for _, r := range l.Initial {
		region("initial", r)
	}
	region("condition", l.Condition)
	for _, local := range l.Locals {
		region(fmt.Sprintf("local %s definition=%v", local.Name, local.Definition), local.Value)
	}
	for _, r := range l.Step {
		region("step", r)
	}
	out.WriteString("  end loop\n")
}
