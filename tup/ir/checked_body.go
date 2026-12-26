package ir

import (
	"crypto/sha256"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/rowland/tuppence/tup/ast"
)

// CheckedBody is local to one function. Positions and links are one-based;
// zero means absent. Unsupported identifies a failed attempt, never a prefix
// that a consumer could execute. Result is the final operation's position.
// For a terminal fallback, consult FallbackTests before scheduling operations.
type CheckedBody struct {
	Owner             FunctionID
	Scope             ScopeID
	Unsupported       Span
	UnsupportedCall   ExprID            // diagnostic only: failed selection, never executable
	EntrySourceSHA256 [sha256.Size]byte // primary main only; no source buffers in IR
	Operations        []BodyOperation
	Result            int
	BareReturn        bool        // terminal entry return without a result operation
	fallbackStart     int         // first operand, one-based; losing the tests must not turn a chain into statements
	fallback          []TruthPlan // non-final tests of the terminal suffix, never prefix statements
	namedOperands     []bodyOperand
	aliases           []bodyAlias
}

// Keep each written read independent of replaceable executable Uses.
type bodyOperand struct {
	operation int
	arm       int // 0 for the operation itself, 1 for true, 2 for false
	call      ExprID
	slot      int // source order, before formal argument mapping
	use       BodyUse
}

func (b *CheckedBody) allowsBareReturn(fn Function) bool {
	return b.isEntry() && fn.Effect == Effectful && len(fn.Parameters) == 0 && fn.Result == 0 && !fn.ResultPending
}

type BodyOperation struct {
	Reserve       *CheckedReservation
	Shift         *ArrayShift // Loop operands are in Uses, not ArrayShift.Source.
	StringLiteral *StringLiteralTemplate
	Index         *CheckedIndex

	Sizeof     int // one-based formal for a checked layout query; Uses retains its spelling
	Origin     Span
	Name       string
	Definition Span
	Integer    *CallArgument
	Choice     *CheckedChoice
	Call       ExprID
	propagate  bool
	receiver   ExprID // checked producer of a written call-result receiver, not an infix operand
	inverted   ExprID // != only: the lexical equality call whose Bool result is inverted
	Uses       []BodyUse
	Plan       ResolvedCallPlan
	Result     TypeID
	Effect     EffectKind
}

// Propagates reports a statement try whose error exits the current function.
func (op BodyOperation) Propagates() bool { return op.propagate }

// InvertsEquality belongs to the written comparison, not its selected function.
func (op BodyOperation) InvertsEquality() bool { return op.inverted != 0 }

// Neither link is set for an inline literal.
type BodyUse struct {
	Origin                Span
	Name                  string
	Definition, Parameter int
}

func (b *CheckedBody) isEntry() bool { return b != nil && b.EntrySourceSHA256 != [sha256.Size]byte{} }

func (b *CheckedBody) definition(name string) int {
	if name != "" {
		for i, op := range b.Operations {
			if op.Name == name {
				return i + 1
			}
		}
	}
	return 0
}

// Only bindings before the call are visible, including on an assignment RHS.
func (b *CheckedBody) shadowsHead(fn Function, before int, qualifier, name string) bool {
	if qualifier != "" {
		name = qualifier
	}
	def := b.definition(name)
	return def != 0 && def <= before || namedParameterIndex(fn.Parameters, name) >= 0
}

func (b *CheckedBody) shadowsCall(p *IndexedProgram, fn Function, before int, call CallExpr) bool {
	return b.shadowsHead(fn, before, call.Qualifier, call.Name) && !p.hasHomeCandidate(call)
}

func (b *CheckedBody) reference(fn Function, name string, span Span) (BodyUse, bool) {
	u := BodyUse{Origin: span, Name: name, Definition: b.definition(name)}
	if u.Definition == 0 {
		u.Parameter = namedParameterIndex(fn.Parameters, name) + 1
	}
	return u, u.Definition != 0 || u.Parameter != 0
}

func nilBodyNode(node ast.Node) bool {
	v := reflect.ValueOf(node)
	return node == nil || v.Kind() == reflect.Pointer && v.IsNil()
}

// Both spellings of a constructor need a producer edge, just like an
// ordinary nested call. A result type alone cannot schedule the operand.
func nestedBodyCall(e ast.Expression) bool {
	switch n := e.(type) {
	case *ast.FunctionCall:
		return n != nil
	case *ast.TypeConstructorCall:
		return n != nil
	}
	return false
}

func (b *CheckedBody) observe(p *IndexedProgram, fn Function, node ast.Node, id ExprID, terminal bool, env templateEnvironment) {
	b.observeExpression(p, fn, node, id, terminal, env, nil)
}

func (b *CheckedBody) observeExpression(p *IndexedProgram, fn Function, node ast.Node, id ExprID, terminal bool, env templateEnvironment, operands operandResults) {
	if b == nil || b.Unsupported.Valid() {
		return
	}
	op := BodyOperation{}
	if n, ok := node.(*ast.Assignment); ok {
		// Assignment wrappers carry no span. Keep the identifier and RHS separately.
		if n == nil {
			b.Unsupported = fn.Origin.Primary
			return
		}
		if lhs, ok := n.Left.(*ast.OrdinalAssignmentLHS); ok && lhs != nil && len(lhs.Identifiers) > 0 && lhs.Identifiers[0] != nil {
			op.Definition = bindingSite(n, p.SourceFiles).Primary
		}
		name, expr := immutableBinding(n)
		if name == nil || namedParameterIndex(fn.Parameters, name.Name) >= 0 {
			b.Unsupported = op.Definition
			if !b.Unsupported.Valid() {
				b.Unsupported = fn.Origin.Primary
			}
			return
		}
		op.Name = name.Name
		node = expr
	}
	if nilBodyNode(node) {
		b.Unsupported = fn.Origin.Primary
		return
	}
	span := parsedFunctionOriginNode(node, p.SourceFiles).Primary
	if !fn.Origin.Primary.contains(span) || span.Start >= span.End {
		b.Unsupported = fn.Origin.Primary
		return
	}
	op.Origin = span
	expr, _ := node.(ast.Expression)
	head, args, call := p.concreteCallHead(b.Scope, expr)
	if text, literal := expr.(*ast.StringLiteral); literal && op.Name != "" {
		op.Effect = EffectPure
		if !p.bindStringLiteral(b.Scope, fn, text, &op) {
			b.Unsupported = span
			return
		}
	} else if computed, ok := operands[node]; ok && terminal {
		op = computed
	} else if _, written := node.(*ast.FunctionCall); !written && !call {
		// Inferred reads acquire their type after producer plans are selected.
		name := parsedCallArgumentValueName(expr)
		result := fn.Result
		if terminal && p.unionResult(result) {
			u, _ := p.findType(result)
			result = p.FalliblePayload(u)
			if read := p.typedRead(fn, env, name); read.computed.Valid() {
				result = read.computed
			}
		}
		scalar := terminal && (p.checkedScalar(result) || fn.ResultPending && b.isEntry() ||
			!fn.ResultPending && p.checkedIdentity(fn, b, len(b.Operations), name, result))
		if scalar {
			op.Result, op.Effect = result, EffectPure
		}
		if empty := p.emptyReadType(b.Scope, fn, env, name); terminal && empty.Valid() {
			op.Result, op.Effect = empty, EffectPure
			op.Uses = []BodyUse{{Name: name, Origin: span}}
		} else if scalar && name != "" {
			use, ok := b.reference(fn, name, span)
			if !ok {
				b.Unsupported = span
				return
			}
			op.Uses = []BodyUse{use}
		} else {
			if op.Name == "" && !scalar {
				b.Unsupported = span
				return
			}
			arg, ok := p.foldInteger(expr, env)
			if signedInteger(expr) {
				arg, ok = p.parsedCallArgumentFromExpression(b.Scope, fn.Origin, expr, fn.ID)
			}
			if !ok || arg.IntegerLiteral == nil {
				b.Unsupported = span
				return
			}
			op.Integer = &arg
		}
	} else {
		n, _ := node.(*ast.FunctionCall)
		op.Call = id
		if n != nil && (head.Qualifier != "" || !call) {
			child, method := callResultHead(n)
			if recorded, ok := p.findCall(id); ok &&
				(head.Qualifier != "" && recorded.Receiver == head.Qualifier && recorded.Name == head.Name ||
					child != nil && recorded.CallReceiver && recorded.Name == method) {
				args = receiverArguments(n)
				head, call = recorded, true
			}
		}
		if !call || n != nil && n.FunctionBlock != nil || b.shadowsCall(p, fn, len(b.Operations), head) {
			b.Unsupported = span
			b.Operations = append(b.Operations, op)
			return
		}
		start := len(b.Operations)
		_, curry, ok := lowerArguments(args, func(e ast.Expression) (CallArgument, bool) {
			if nilBodyNode(e) {
				return CallArgument{}, false
			}
			use := BodyUse{Origin: parsedFunctionOriginNode(e, p.SourceFiles).Primary}
			if computed, ok := operands[e]; ok {
				b.Operations = append(b.Operations, computed)
				use.Definition = len(b.Operations)
			} else if nestedBodyCall(e) {
				arg, ok := p.nestedCallArgument(b.Scope, e, true)
				if !ok || !arg.FromCall.Valid() || !p.checkedNestedResult(b.Scope, arg.Type) {
					return CallArgument{}, false
				}
				b.observeExpression(p, fn, e, arg.FromCall, false, env, operands)
				if b.Unsupported.Valid() {
					return CallArgument{}, false
				}
				use.Definition = len(b.Operations)
				if head.CallReceiver && len(op.Uses) == 0 {
					op.receiver = arg.FromCall
				}
			} else if name := parsedCallArgumentValueName(e); name != "" {
				var ok bool
				use, ok = b.reference(fn, name, use.Origin)
				if !ok {
					return CallArgument{}, false
				}
			} else if _, literal := e.(*ast.StringLiteral); literal {
				call, ok := p.findCall(id)
				if !ok || len(op.Uses) >= len(call.Arguments) || call.Arguments[len(op.Uses)].StringLiteral == nil {
					return CallArgument{}, false
				}
			} else if _, folded := p.foldInteger(e, env); !folded && !signedInteger(e) {
				return CallArgument{}, false
			}
			op.Uses = append(op.Uses, use)
			return CallArgument{}, true
		})
		if !ok || curry || !id.Valid() {
			// A failed argument tree leaves only the direct diagnostic site.
			b.Operations = b.Operations[:start]
			op.Uses = nil
			op.receiver = 0
			b.Unsupported = span
			// Keep the direct site pending for eligibility, never execution.
			b.Operations = append(b.Operations, op)
			return
		}
	}
	b.Operations = append(b.Operations, op)
	if terminal {
		b.Result = len(b.Operations)
	}
}

// A concrete String formal can be returned directly, including the constructed
// value exposed as a parameter in a loop exit frame. Truth predicates still
// require a single identity operation with no prefix.
func (p IndexedProgram) checkedIdentity(fn Function, b *CheckedBody, before int, name string, actual TypeID) bool {
	if before == 0 && fn.loop == nil && p.truthIdentity(fn, name) {
		return true
	}
	if fn.Generic {
		return false
	}
	// A forwarded call retains its own union or concrete member identity.
	if i := b.definition(name); i != 0 && i <= before {
		def := b.Operations[i-1]
		if !def.Call.Valid() || def.Result != actual || !p.forwardableResult(actual) {
			return false
		}
		if fn.ResultPending {
			return b.isEntry()
		}
		return p.acceptsResult(fn.Result, actual) && (!p.unionResult(fn.Result) || p.hasSuccess(fn.Result))
	}
	i := namedParameterIndex(fn.Parameters, name)
	return name != "" && i >= 0 && fn.Parameters[i].Type == fn.Result && p.checkedString(b.Scope, fn.Result)
}

func (p IndexedProgram) checkedResultRead(fn Function, b *CheckedBody, before int, op BodyOperation) bool {
	return p.checkedScalar(op.Result) || op.Integer == nil && len(op.Uses) == 1 && p.checkedIdentity(fn, b, before, op.Uses[0].Name, op.Result)
}

// A nested call can supply a string without extending integer expressions
// or treating another wrapper over the same byte storage as String.
func (p IndexedProgram) checkedNestedResult(scope ScopeID, id TypeID) bool {
	if p.checkedScalar(id) {
		return true
	}
	return p.checkedString(scope, id)
}

// Scalar expressions require an I64-backed nominal type.
func (p IndexedProgram) checkedScalar(id TypeID) bool {
	typ, ok := p.findType(id)
	return ok && typ.Kind == TypeNominal && typ.Representation == StorageI64
}

func (p IndexedProgram) straightLineSignature(f Function) bool {
	t, _ := p.findType(f.Result)
	if f.Generic || f.Any || t.Kind == TypeArray || f.DeclaredArrayUnion {
		return false
	}
	for _, param := range f.Parameters {
		t, _ := p.findType(param.Type)
		if param.Rest || t.Kind == TypeArray {
			return false
		}
	}
	return true
}

func (p IndexedProgram) checkedTarget(r CallCandidateResult) (Function, bool) {
	if len(r.Functions) != 1 || r.OverloadAmbiguity != nil {
		return Function{}, false
	}
	f, ok := p.findFunction(r.Functions[0])
	if !ok || f.ResultPending {
		return Function{}, false
	}
	if !f.Generic {
		return f, p.straightLineSignature(f)
	}
	return p.checkedIntegerCall(f, r)
}

// IntegerOperand reports whether an already resolved argument can be lowered
// as an integer value without executing a conversion.
func (a ResolvedCallArgument) IntegerOperand(integer TypeID) bool {
	return a.Cast == 0 && (a.Adaptation == AdaptExact && a.Source.Type == integer ||
		a.Adaptation == AdaptLiteral && a.Storage == StorageI64 && a.Constructor.Valid() && a.Source.IntegerLiteral != nil)
}

// Execution still uses the declaration ID as the callee key. Only one
// substitution, the definition's lexical I64-backed Int, may use that key.
func (p IndexedProgram) checkedIntegerCall(f Function, r CallCandidateResult) (Function, bool) {
	if !f.Generic || r.Call.Curry || len(r.GenericBindings) != 1 || len(r.Call.Arguments) > len(f.Parameters) {
		return Function{}, false
	}
	bound := r.GenericBindings[0]
	if bound.Candidate != f.ID || len(bound.TypeArguments) != 1 || !bound.TypeArguments[0].Valid() || len(r.OperationEvidence) != len(f.Requirements) {
		return Function{}, false
	}
	integer := bound.TypeArguments[0]
	if bound.Deferred || len(r.Call.Arguments) < len(f.Parameters) {
		// Signature matching defers even literals in fixed slots. Only the
		// ordinary plan can discharge those; never infer a binder from it.
		plan, ok := p.ResolveCallPlan(r.Call, f.ID)
		if !ok || plan.Rest != nil || len(plan.Arguments)+len(plan.Defaults) != len(f.Parameters) {
			return Function{}, false
		}
		if len(plan.Defaults) != 0 {
			// Only scalar switches and loops admit fixed slots alongside the binder.
			if f.selection == nil && f.loop == nil {
				return Function{}, false
			}
			if _, ok := p.integerDefaults(f, plan); !ok {
				return Function{}, false
			}
		}
		literal := false
		for _, arg := range plan.Arguments {
			if !arg.IntegerOperand(integer) {
				return Function{}, false
			}
			if arg.Adaptation == AdaptLiteral {
				if f.Parameters[arg.Parameter].Type != integer {
					return Function{}, false
				}
				literal = true
			}
		}
		if bound.Deferred && !literal {
			return Function{}, false
		}
	} else {
		for _, arg := range r.Call.Arguments {
			if arg.Type != integer {
				return Function{}, false
			}
		}
	}
	if f.selection != nil {
		if integer != f.Result || !p.switchSignature(f) {
			return f, false
		}
		_, ok := p.integerProviders(f, integer, bound.ProjectedResult, r.OperationEvidence)
		return f, ok
	}
	if f.loop != nil {
		return f, integer == f.loop.Integer && p.validateLoop(f, r.OperationEvidence, nil)
	}
	if f.Conditional != nil {
		concrete, ok := p.integerConditional(f, r.OperationEvidence)
		return concrete, ok && concrete.Result == integer
	}
	concrete, ok := p.integerConstruction(f, r.OperationEvidence)
	return concrete, ok && concrete.Result == integer
}

// Replay requirements in declaration order at the definition site. Loop body
// validation without a call needs the providers even when no evidence was supplied.
func (p IndexedProgram) integerProviders(f Function, integer, projected TypeID, evidence []GenericOperationEvidence) ([]GenericOperationEvidence, bool) {
	d, ok := p.findDeclaration(f.Declaration)
	if !ok || evidence != nil && len(evidence) != len(f.Requirements) {
		return nil, false
	}
	providers := evidence
	if evidence == nil {
		providers = make([]GenericOperationEvidence, len(f.Requirements))
	}
	m := genericArgumentMatch{TypeArguments: []TypeID{integer}}
	for i, req := range f.Requirements {
		id, _, _ := p.checkDirectOperation(f, req, d.Scope, m, projected)
		if !id.Valid() {
			return nil, false
		}
		want := GenericOperationEvidence{Candidate: f.ID, Operation: id}
		if evidence == nil {
			providers[i] = want
		} else if evidence[i] != want {
			return nil, false
		}
	}
	return providers, true
}

// Capture only the terminal operand, independently of executable operations.
// Calls use the final selection; named reads use their lexical definition.
type returnValue struct {
	at   Origin
	call ExprID
	typ  TypeID
}

func (r bodyReads) returnOperand(expr ast.Expression, root ExprID) returnValue {
	if nilBodyNode(expr) {
		return returnValue{}
	}
	value := returnValue{at: parsedFunctionOriginNode(expr, r.p.SourceFiles), call: root}
	if !root.Valid() {
		value.typ = r.p.typedRead(*r.fn, r.env, parsedBareName(expr)).computed
	}
	return value
}

func (p IndexedProgram) returnType(value returnValue, selected map[ExprID]CallCandidateResult) TypeID {
	if !value.call.Valid() {
		return value.typ
	}
	r, ok := selected[value.call]
	if !ok || !r.Call.completeResultCall() || r.Call.Indirect != nil {
		return 0
	}
	actual, _ := p.selectedCallResult(r.Call, r, true)
	return actual
}

// Return the actual exit type, not its destination: widening must not erase
// which errors escaped. A missing operand proves neither match nor mismatch.
func (p IndexedProgram) checkReturnValue(expected TypeID, value returnValue, selected map[ExprID]CallCandidateResult) (TypeID, *Diagnostic) {
	if !value.at.Valid() {
		return 0, nil
	}
	if !p.typedCallValue(expected) {
		return 0, nil
	}
	actual := p.returnType(value, selected)
	if !p.typedCallValue(actual) {
		return 0, nil
	}
	return p.admitReturn(expected, actual, value.at)
}

// Both operands have already been validated, either directly or as part
// of a closed result union at a transfer boundary.
func (p IndexedProgram) admitReturn(expected, actual TypeID, at Origin) (TypeID, *Diagnostic) {
	var equal, known bool
	if target, _ := p.findType(expected); target.Kind == TypeUnion {
		equal, known = p.coversReturnType(actual, target)
	} else {
		equal, known = p.compareValueTypes(actual, expected, make(map[[2]TypeID]bool))
	}
	if !known {
		return 0, nil
	}
	if equal {
		return actual, nil
	}
	d := parsedCallDiagnostic(at, "BODY_RESULT_MISMATCH", "returned value does not match the declared result type")
	return 0, &d
}

func (p *IndexedProgram) publishCheckedBodies(pending []pendingCallBody, selected map[ExprID]CallCandidateResult) {
	for i, sites := range pending {
		fn := &p.Functions[i]
		p.checkSelectedEffects(*fn, p.Calls[sites.first:sites.end], selected, 0)
		before := len(p.Diagnostics)
		for _, exit := range sites.exits {
			if d := p.checkTerminal(fn.Result, exit, selected); d != nil {
				p.Diagnostics = append(p.Diagnostics, *d)
			}
		}
		if len(p.Diagnostics) != before {
			continue
		}
		b := sites.body
		if b == nil || !p.straightLineSignature(*fn) {
			continue
		}

		// Effects have already been checked for every selected call.
		attempted := b.isEntry()
		for j := range b.Operations {
			op := &b.Operations[j]
			if !op.Call.Valid() {
				continue
			}
			indexed := j > 0 && b.Operations[j-1].Index != nil
			r, found := selected[op.Call]
			f, eligible := p.checkedTarget(r)
			// An unresolved direct call is a failed attempt. A selected
			// array, rest or generic target belongs to another analysis.
			attempted = attempted || !found || eligible
			if op.Origin == b.Unsupported {
				break
			}
			var plan ResolvedCallPlan
			ok := false
			if eligible {
				plan, ok = p.ResolveCallPlan(r.Call, f.ID)
			}
			if ok && indexed {
				ok = indexConsumerPlan(f, plan, b.Operations[j-1].Result)
			}
			if ok && len(b.fallback) == 0 && j+1 == b.Result && fn.Result.Valid() && !p.acceptsResult(fn.Result, f.Result) {
				// Keep non-scalar conversions on their existing analysis path.
				if p.checkedScalar(fn.Result) && (p.checkedScalar(f.Result) || indexed) {
					p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(Origin{Primary: op.Origin}, "BODY_RESULT_MISMATCH", "returned call does not match the declared result type"))
				}
				ok = false
			}
			if !ok {
				b.Unsupported = op.Origin
				b.UnsupportedCall = op.Call
				break
			}
			plan.detachBodySources()
			op.Plan, op.Result, op.Effect = plan, f.Result, f.Effect
		}
		if !b.Unsupported.Valid() && b.Result != 0 && fn.ResultPending {
			op := &b.Operations[b.Result-1]
			if !op.Call.Valid() && !op.emptyRead() {
				op.Result = p.inferredBodyResult(*fn, b, *op)
				if !p.checkedResultRead(*fn, b, b.Result-1, *op) {
					b.Unsupported = op.Origin
				}
			}
		}
		// checkTerminal owns reachability and all return checks for ||.
		if len(b.fallback) == 0 {
			if d := b.scalarResultError(*fn); d != nil {
				p.Diagnostics = append(p.Diagnostics, *d)
			}
		} else if b.Unsupported.Valid() {
			continue
		}
		if b.Unsupported.Valid() {
			if !attempted {
				continue
			}
			b.Operations = nil
			b.aliases = nil
			b.Result = 0
			b.BareReturn = false
		}
		// Plans already came from the selected candidates above.
		if !p.validCheckedBodyStructure(*fn, b) || p.diagnosedChild(fn.Origin) {
			continue
		}
		if d := b.unusedError(); d != nil {
			p.Diagnostics = append(p.Diagnostics, *d)
			continue
		}
		b.namedOperands = b.collectNamedOperands()
		fn.StraightLine = b
	}
}

// Only published straight-line bodies have stable slots; loop regions
// resolve their parameters against a changing frame.
func (b *CheckedBody) collectNamedOperands() []bodyOperand {
	var reads []bodyOperand
	record := func(i, arm int, op *BodyOperation) {
		for j, use := range op.Uses {
			if use.Name != "" {
				reads = append(reads, bodyOperand{i + 1, arm, op.Call, j, use})
			}
		}
	}
	for i := range b.Operations {
		op := &b.Operations[i]
		record(i, 0, op)
		if c := op.Choice; c != nil {
			record(i, 1, &c.True)
			record(i, 2, &c.False)
		}
	}
	return reads
}

// Keep plan evidence independent of mutable CallTable payloads.
func (plan ResolvedCallPlan) detachBodySources() {
	for k := range plan.Arguments {
		plan.Arguments[k].Source = plan.Arguments[k].Source.cloneBodySource()
	}
}

func (src CallArgument) cloneBodySource() CallArgument {
	if src.localSource != nil {
		source := *src.localSource
		src.localSource = &source
	}
	if src.StringLiteral != nil {
		literal := *src.StringLiteral
		src.StringLiteral = &literal
	}
	if src.fold != nil {
		src = src.cloneFold()
	} else if src.IntegerLiteral != nil {
		literal := *src.IntegerLiteral
		literal.Magnitude = slices.Clone(literal.Magnitude)
		src.IntegerLiteral = &literal
	}
	if src.Ordinal != nil {
		ordinal := *src.Ordinal
		src.Ordinal = &ordinal
	}
	return src
}

func (b *CheckedBody) scalarSource(fn Function, op BodyOperation) (*CallArgument, TypeID) {
	if op.Choice != nil || op.Sizeof != 0 {
		// The input is a test or layout operand, not the returned value.
		return nil, op.Result
	}
	if len(op.Uses) == 1 {
		return b.scalarUse(fn, op.Uses[0])
	}
	return op.Integer, 0
}

func (b *CheckedBody) scalarUse(fn Function, u BodyUse) (*CallArgument, TypeID) {
	if u.Definition != 0 {
		def := b.Operations[u.Definition-1]
		return def.Integer, def.Result
	}
	if u.Parameter != 0 {
		return nil, fn.Parameters[u.Parameter-1].Type
	}
	return nil, 0
}

// Only integer templates default. A computed read keeps its producer's type.
func (p IndexedProgram) inferredBodyResult(fn Function, b *CheckedBody, op BodyOperation) TypeID {
	value, actual := b.scalarSource(fn, op)
	if value != nil {
		actual, _ = p.defaultLiteralType(b.Scope, *value)
	}
	return actual
}

// Report source errors before structural validation discards the body. A
// returned template is contextual, but a call or parameter has a fixed type.
func (b *CheckedBody) scalarResultError(fn Function) *Diagnostic {
	expected := fn.Result
	if !b.Unsupported.Valid() && b.Result != 0 {
		if op := b.Operations[b.Result-1]; op.Choice == nil {
			expected = op.Result
		}
	}
	d, _ := b.scalarValueError(fn, expected)
	return d
}

// Return a nonmatching source type even when the consumer, not the
// enclosing function, owns the type constraint.
func (b *CheckedBody) scalarValueError(fn Function, expected TypeID) (*Diagnostic, TypeID) {
	if b.Unsupported.Valid() || b.Result == 0 {
		return nil, 0
	}
	op := b.Operations[b.Result-1]
	if op.Call.Valid() || !op.Result.Valid() {
		return nil, 0
	}
	value, actual := b.scalarSource(fn, op)

	at := Origin{Primary: op.Origin}
	if value != nil && !value.LiteralApplicability.Allows(value.LiteralNegated, StorageI64) {
		d := parsedCallDiagnostic(at, "BODY_INTEGER_RANGE", "returned integer is outside the signed 64-bit range")
		return &d, 0
	}
	if !expected.Valid() && actual.Valid() && actual != op.Result {
		return nil, actual
	}
	if expected.Valid() && actual.Valid() && actual != expected {
		d := parsedCallDiagnostic(at, "BODY_RESULT_MISMATCH", "returned value does not match the declared result type")
		return &d, actual
	}
	return nil, 0
}

func (b *CheckedBody) effectError(caller EffectKind) *Diagnostic {
	for _, op := range b.Operations {
		if d := bodyEffectError(caller, op.Effect, op.Origin); d != nil {
			return d
		}
	}
	return nil
}

func bodyEffectError(caller, target EffectKind, at Span) *Diagnostic {
	if caller == EffectPure && target == Effectful {
		d := parsedCallDiagnostic(Origin{Primary: at}, "BODY_EFFECT", "a pure function cannot call an effectful function")
		return &d
	}
	return nil
}

func (b *CheckedBody) unusedError(consumers ...BodyOperation) *Diagnostic {
	used := make([]bool, len(b.Operations)+1)
	mark := func(a *CallArgument) {
		if a != nil && a.fold != nil {
			for _, r := range a.fold.reads {
				used[b.definition(r.Name)] = true
			}
		}
	}
	for _, op := range b.Operations {
		mark(op.Integer)
		if c := op.Choice; c != nil {
			for _, arm := range []BodyOperation{c.True, c.False} {
				for _, u := range arm.Uses {
					used[u.Definition] = true
				}
			}
		}
		for _, a := range op.Plan.Arguments {
			mark(&a.Source)
		}
		for _, use := range op.Uses {
			used[use.Definition] = true
		}
	}
	// A guard reads prefix definitions without adding its comparisons or
	// alternative results to the list of stand-alone statements.
	for _, op := range consumers {
		for _, use := range op.Uses {
			used[use.Definition] = true
		}
	}
	for i, op := range b.Operations {
		if op.Name != "" && !used[i+1] {
			d := parsedCallDiagnostic(Origin{Primary: op.Definition}, "BODY_UNUSED_BINDING", fmt.Sprintf("unused local binding %q", op.Name))
			return &d
		}
		if op.Name == "" && !used[i+1] && !b.resultOperand(i) && !op.propagate && op.Effect == EffectPure {
			d := parsedCallDiagnostic(Origin{Primary: op.Origin}, "BODY_UNUSED_PURE_CALL", "unused result of a pure call")
			return &d
		}
	}
	return nil
}

func (b CheckedBody) dump(out *strings.Builder) {
	fmt.Fprintf(out, "  checked_body owner=%d scope=%d result=%d unsupported=%v\n", b.Owner, b.Scope, b.Result, b.Unsupported)
	if b.BareReturn {
		out.WriteString("    bare_return\n")
	}
	if b.isEntry() {
		fmt.Fprintf(out, "    entry_source_sha256=%x\n", b.EntrySourceSHA256)
	}
	if b.UnsupportedCall.Valid() {
		fmt.Fprintf(out, "    unsupported_call=%d\n", b.UnsupportedCall)
	}
	for i, plan := range b.fallback {
		fmt.Fprintf(out, "    fallback operand=%d truth=%d predicate=%d\n", b.fallbackStart+i, plan.Mode, plan.Predicate)
	}
	dumpBodyOperations(out, b.Operations)
}

func dumpBodyOperations(out *strings.Builder, ops []BodyOperation) {
	for i, op := range ops {
		fmt.Fprintf(out, "    %d", i+1)
		dumpBodyOperation(out, op)
	}
}

func dumpBodyOperation(out *strings.Builder, op BodyOperation) {
	fmt.Fprintf(out, " at=%v", op.Origin)
	if op.propagate {
		out.WriteString(" try=true")
	}
	if op.receiver.Valid() {
		fmt.Fprintf(out, " receiver=call%d", op.receiver)
	}
	if op.InvertsEquality() {
		out.WriteString(" invert=true")
	}
	if op.Sizeof != 0 {
		fmt.Fprintf(out, " sizeof=%d use=%q@%v result=%d effect=%d\n", op.Sizeof, op.Uses[0].Name, op.Uses[0].Origin, op.Result, op.Effect)
		return
	}
	if op.Name != "" {
		fmt.Fprintf(out, " define=%s@%v", op.Name, op.Definition)
	}
	if a := op.Reserve; a != nil {
		if len(op.Uses) != 0 {
			fmt.Fprintf(out, " reserve=%s@%v capacity=%+v result=%d effect=%d\n", a.Element, a.Site, op.Uses, op.Result, op.Effect)
			return
		}
		fmt.Fprintf(out, " reserve=%s@%v capacity=%q@%v constructor=%d result=%d effect=%d\n", a.Element, a.Site, a.Capacity.Text, a.Capacity.Origin.Primary, a.Capacity.Constructor, op.Result, op.Effect)
		return
	}
	if s := op.Shift; s != nil {
		if args := op.Plan.Arguments; len(args) == 2 {
			labels := relayLabels([]CallArgument{args[0].Source, args[1].Source})
			if labels != ([2]relayLabel{}) {
				fmt.Fprintf(out, " labels=%v slots=[%d %d]", labels, args[0].Parameter, args[1].Parameter)
			}
		}
		fmt.Fprintf(out, " shift=%s callee=%d input=%d element=%d uses=%+v result=%d effect=%d\n", s.Operator, s.Callee, s.Input, s.Element, op.Uses, op.Result, op.Effect)
		return
	}
	if s := op.StringLiteral; s != nil {
		fmt.Fprintf(out, " string=%q bytes=%x result=%d effect=%d\n", s.Text, s.Value, op.Result, op.Effect)
		return
	}
	if x := op.Index; x != nil {
		fmt.Fprintf(out, " index=%d at=%v uses=%+v success=%d effect=%d\n      fallback", x.Function, x.Access, op.Uses, op.Result, op.Effect)
		dumpBodyOperation(out, x.Fallback)
		return
	}
	if op.Integer != nil {
		if op.Result.Valid() {
			fmt.Fprintf(out, " result=%d effect=%d", op.Result, op.Effect)
		}
		if op.Integer.FoldedSource != "" {
			fmt.Fprintf(out, " folded=%q", op.Integer.FoldedSource)
			if f := op.Integer.fold; f != nil && len(f.reads) > 0 {
				fmt.Fprintf(out, " reads=%+v", f.reads)
			}
		}
		l := op.Integer.IntegerLiteral
		fmt.Fprintf(out, " integer=%q sign=%d negated=%t base=%d magnitude=%x at=%v\n", l.Text, l.Sign, op.Integer.LiteralNegated, l.Base, l.Magnitude, l.Origin.Primary)
		return
	}
	if c := op.Choice; c != nil {
		u := op.Uses[0]
		if u.Parameter != 0 {
			fmt.Fprintf(out, " parameter=%d producer=%d", u.Parameter, c.producer)
		}
		fmt.Fprintf(out, " choice=%q@%v definition=%d truth=%d predicate=%d result=%d effect=%d\n", u.Name, u.Origin, u.Definition, c.Truth.Mode, c.Truth.Predicate, op.Result, op.Effect)
		out.WriteString("      true")
		dumpBodyOperation(out, c.True)
		out.WriteString("      false")
		dumpBodyOperation(out, c.False)
		return
	}
	if op.Call == 0 {
		u := op.Uses[0]
		fmt.Fprintf(out, " return=%q definition=%d parameter=%d result=%d effect=%d\n", u.Name, u.Definition, u.Parameter, op.Result, op.Effect)
		return
	}
	fmt.Fprintf(out, " call=%d function=%d result=%d effect=%d defaults=%v rest=%v\n", op.Call, op.Plan.Function, op.Result, op.Effect, op.Plan.Defaults, op.Plan.Rest)
	for j, u := range op.Uses {
		a := op.Plan.Arguments[j]
		fmt.Fprintf(out, "      use=%q@%v definition=%d parameter=%d slot=%d adaptation=%d cast=%d constructor=%d storage=%d type=%d negated=%t\n", u.Name, u.Origin, u.Definition, u.Parameter, a.Parameter, a.Adaptation, a.Cast, a.Constructor, a.Storage, a.ResolvedType, a.Source.LiteralNegated)
	}
}
