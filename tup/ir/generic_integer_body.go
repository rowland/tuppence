package ir

import (
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

// IntegerCallee checks the selected call before looking up or reusing a
// specialized executable. Only the detached signature is rewritten.
func (p IndexedProgram) IntegerCallee(op BodyOperation, integer TypeID) (Function, bool) {
	f, ok := p.findFunction(op.Plan.Function)
	call, found := p.findCall(op.Call)
	if !ok || !found || call.Origin.Primary != op.Origin || !f.Generic || !p.validBodyCall(op) {
		return Function{}, false
	}
	if f.loop != nil {
		// validBodyCall already checked the open terms and concrete loop.
		if integer != f.loop.Integer {
			return Function{}, false
		}
		f = loopFrame(f, integer)
		f.loop = nil // LoopBody supplies a detached plan by declaration ID.
		return f, true
	}
	if op.Result != integer {
		return Function{}, false
	}
	if f.selection != nil {
		f.Parameters = slices.Clone(f.Parameters)
		for i := range f.Parameters {
			f.Parameters[i].Type = integer
		}
		return f, true
	}
	if c := f.Conditional; c != nil {
		concrete, ok := p.integerConditional(f, nil)
		if !ok {
			return Function{}, false
		}
		copy := *c
		ops := CheckedRegion{Operations: []BodyOperation{c.Condition, c.True, c.False}}.clone().Operations
		copy.Condition, copy.True, copy.False = ops[0], ops[1], ops[2]
		concrete.Conditional = &copy
		return concrete, true
	}
	if f.StraightLine == nil || !p.validCheckedBody(f) {
		return Function{}, false
	}
	concrete, ok := p.integerBodySignature(f, f.StraightLine.Scope)
	if !ok {
		return Function{}, false
	}
	body := *concrete.StraightLine
	body.Operations = CheckedRegion{Operations: body.Operations}.clone().Operations
	concrete.StraightLine = &body
	return concrete, true
}

// Form a concrete execution view without rewriting the declaration or
// treating a representation-compatible nominal type as Int.
func (p IndexedProgram) integerBodySignature(f Function, scope ScopeID) (Function, bool) {
	if !f.Generic || !f.Valid() || f.Any || f.Cast || f.Effect != EffectPure ||
		len(f.GenericParameters) != 1 || len(f.Parameters) == 0 || f.selection != nil || len(f.OpenCalls) != 0 {
		return Function{}, false
	}
	d, ok := p.findDeclaration(f.Declaration)
	if !ok || d.OwnerType != 0 || len(f.FieldRequirements) != 0 || len(f.Requirements) == 0 {
		return Function{}, false
	}
	owner, ok := p.findScope(d.Scope)
	if !ok || !owner.Initial {
		return Function{}, false
	}
	term, ok := p.findType(f.Result)
	if !ok || term.Kind != TypeGenericParameter || term.Declaration != f.Declaration || term.Name != f.GenericParameters[0] {
		return Function{}, false
	}
	integer, ok := p.ResolveTypeName(scope, "Int")
	if !ok || !p.checkedScalar(integer) {
		return Function{}, false
	}
	f.Parameters = slices.Clone(f.Parameters)
	for i, param := range f.Parameters {
		if param.Type != f.Result || param.Default.Valid() || param.Rest || param.Name == term.Name {
			return Function{}, false
		}
		f.Parameters[i].Type = integer
	}
	f.Generic = false
	f.GenericParameters = nil
	f.Requirements = nil
	f.FieldRequirements = nil
	f.Result = integer
	return f, true
}

// Specialize the binder call head only. The written arguments, assignments,
// reads and source positions still go through ordinary checked operations.
func (p *IndexedProgram) checkIntegerBody(body parsedCallBody, expr ast.Node) bool {
	original := p.Functions[body.index]
	fn, ok := p.integerBodySignature(original, body.callScope)
	if !ok {
		return false
	}
	if n, ok := expr.(*ast.IfExpression); ok {
		return p.checkIntegerConditional(body, original, fn, n)
	}
	if !slices.ContainsFunc(original.Requirements, func(r OperationRequirement) bool {
		return r.Name == "new" && r.Result == original.Result && len(r.Literals) == 1
	}) {
		return false
	}
	body.integerBinder = original.GenericParameters[0]
	trial := p.guardProbe()
	trial.Functions[body.index] = fn
	var returns []pendingArrayReturn
	b := trial.collectBodyCalls(body, &returns, make(map[*ast.FunctionDeclaration]templatePrefix), make(map[ExprID]bool), nil, nil)
	if b == nil || b.Unsupported.Valid() || b.Result == 0 || len(returns) != 0 || len(trial.Diagnostics) != len(p.Diagnostics) {
		return false
	}
	trial.Functions[body.index] = original
	next := len(p.Calls)
	for i := range b.Operations {
		op := &b.Operations[i]
		if op.Call.Valid() {
			if next >= len(trial.Calls) || trial.Calls[next].ID != op.Call || !trial.resolveBodyCall(op) {
				return false
			}
			next++
			op.Plan.detachBodySources()
		}
	}
	// Restore the generic row before publishing. Only the complete call
	// suffix and its generated providers may escape this private collection.
	b.namedOperands = b.collectNamedOperands()
	original.StraightLine = b
	if next != len(trial.Calls) || len(trial.Types) != len(p.Types) || !trial.validCheckedBody(original) {
		return false
	}
	trial.Functions[body.index] = original
	p.publishProbe(trial)
	return true
}

// Validate the specialized body against its definition and constructor
// before ordinary operation validation. Do not allow an unsupported prefix
// or a different call with the same scalar result to stand in for it.
func (p IndexedProgram) integerConstruction(f Function, evidence []GenericOperationEvidence) (Function, bool) {
	b := f.StraightLine
	if b == nil || b.Unsupported != (Span{}) || b.UnsupportedCall != 0 || b.Result != len(b.Operations) || b.Result < 1 {
		return Function{}, false
	}
	concrete, ok := p.integerBodySignature(f, b.Scope)
	if !ok {
		return Function{}, false
	}
	constructed := false
	for i, op := range b.Operations {
		// Immutable templates have no provider or runtime type. Ordinary
		// body validation checks their definitions and use edges below.
		if op.Integer != nil && op.Name != "" && op.Call == 0 && i+1 < b.Result && op.Choice == nil && op.Sizeof == 0 {
			continue
		}
		if op.Choice != nil || op.Integer != nil || op.Sizeof != 0 || op.Result != concrete.Result {
			return Function{}, false
		}
		if op.Call == 0 {
			if i+1 != b.Result {
				return Function{}, false
			}
			continue
		}
		call, found := p.findCall(op.Call)
		if !found || call.Origin.Primary != op.Origin || call.Scope != b.Scope {
			return Function{}, false
		}
		if call.Name == "new" {
			if call.Qualifier != "Int" || p.callConstructorType(call) != concrete.Result || b.shadowsHead(f, i, "", f.GenericParameters[0]) || len(call.Arguments) != 1 || call.Arguments[0].IntegerLiteral == nil {
				return Function{}, false
			}
			constructed = true
		} else if call.Qualifier != "" || call.Shorthand {
			return Function{}, false
		}
		// Reconstruct the open operation, preserving literal magnitudes. A
		// selected requirement provider must agree with the body's plan.
		needed := OperationRequirement{Name: call.Name, Result: f.Result, Effect: EffectPure}
		for _, arg := range call.Arguments {
			if arg.Type == concrete.Result {
				arg = CallArgument{Type: f.Result}
			} else if arg.IntegerLiteral == nil {
				return Function{}, false
			}
			needed.appendArgument(arg)
		}
		j := slices.IndexFunc(f.Requirements, func(r OperationRequirement) bool { return sameTupleOperation(r, needed) })
		if j < 0 || evidence != nil && evidence[j] != (GenericOperationEvidence{Candidate: f.ID, Operation: op.Plan.Function}) {
			return Function{}, false
		}
	}
	return concrete, constructed
}
