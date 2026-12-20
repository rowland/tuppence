package ir

import (
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

// The switch signature check admits a single binder alongside fixed Int
// parameters. Only the private checking frame loses that distinction.
func loopFrame(f Function) Function {
	f.Parameters = slices.Clone(f.Parameters)
	for i := range f.Parameters {
		f.Parameters[i].Type = f.Result
	}
	f.Generic = false
	f.GenericParameters = nil
	f.Requirements = nil
	return f
}

func (p *IndexedProgram) checkIntegerLoop(body parsedCallBody) bool {
	n, projection := loopExpression(body.declaration)
	f := p.Functions[body.index]
	if n == nil || projection == nil || len(body.declaration.Body.Body.Statements) != 2 || !f.Generic || !p.switchSignature(f) ||
		len(f.Requirements) == 0 || len(f.OpenCalls)+len(f.FieldRequirements) != 0 {
		return false
	}
	// In this slice the sole prefix constructs the binder. Do not promote a
	// concrete Int constructor or a shadowing value to an open requirement.
	_, rhs := immutableBinding(body.declaration.Body.Body.Statements[0])
	call, ok := rhs.(*ast.FunctionCall)
	body.integerBinder = f.GenericParameters[0]
	if !ok || call == nil || call.ParameterTypes != nil || parsedConstructorBinder(call.Function) != body.integerBinder || namedParameterIndex(f.Parameters, body.integerBinder) >= 0 {
		return false
	}
	trial := p.guardProbe()
	trial.Functions[body.index] = loopFrame(f)
	if !trial.checkLoopBody(body) || len(trial.Diagnostics) != len(p.Diagnostics) || len(trial.Types) != len(p.Types) {
		return false
	}
	f.loop = trial.Functions[body.index].loop
	trial.Functions[body.index] = f
	if !trial.validLoopBody(f) {
		return false
	}
	p.publishProbe(trial)
	return true
}

// Replay open terms from the same one-based reads as the concrete regions.
// A slot initialized from a literal is fixed Int; a read of a binder stays
// open even though its specialized representation is also Int.
func (p IndexedProgram) validLoopTerms(f Function, evidence []GenericOperationEvidence) bool {
	l := f.loop
	d, ok := p.findDeclaration(f.Declaration)
	if !ok || len(l.Prefix) != 1 || len(l.Locals) != 0 || len(l.Prefix[0].Value.Operations) != 1 || len(l.Condition.Operations) != 1 {
		return false
	}
	var binder TypeID
	slots := []TypeID{0}
	for _, a := range f.Parameters {
		if a.Default.Valid() || a.Name == f.GenericParameters[0] {
			return false
		}
		if a.Type != f.Result {
			binder = a.Type
		}
		slots = append(slots, a.Type)
	}
	m := genericArgumentMatch{TypeArguments: []TypeID{f.Result}}
	providers := make([]FunctionID, len(f.Requirements))
	for i, req := range f.Requirements {
		id, _, _ := p.checkDirectOperation(f, req, d.Scope, m, 0)
		if !id.Valid() || evidence != nil && evidence[i] != (GenericOperationEvidence{Candidate: f.ID, Operation: id}) {
			return false
		}
		providers[i] = id
	}
	matches := func(needed OperationRequirement, op BodyOperation) bool {
		i := slices.IndexFunc(f.Requirements, func(req OperationRequirement) bool { return sameTupleOperation(req, needed) })
		return i >= 0 && providers[i] == op.Plan.Function
	}
	ctor := l.Prefix[0].Value.Operations[0]
	call, ok := p.findCall(ctor.Call)
	if !ok || call.Name != "new" || call.Qualifier != "Int" || p.callConstructorType(call) != f.Result || len(call.SelectorTypes) != 0 ||
		len(call.Arguments) != 1 || call.Arguments[0].IntegerLiteral == nil || !matches(integerConstructorRequirement(binder, call.Arguments[0], call.Origin), ctor) {
		return false
	}
	slots = append(slots, binder)
	base := len(slots)
	for _, init := range l.Initial {
		if len(init.Operations) != 1 {
			return false
		}
		op := init.Operations[0]
		if op.Call != 0 || op.Sizeof != 0 {
			return false
		}
		term := f.Result
		if op.Integer == nil {
			if len(op.Uses) != 1 || op.Uses[0].Parameter <= 0 || op.Uses[0].Parameter >= base {
				return false
			}
			term = slots[op.Uses[0].Parameter]
		}
		slots = append(slots, term)
	}
	binary := func(op BodyOperation, result TypeID) bool {
		call, ok := p.findCall(op.Call)
		provider, found := p.findFunction(op.Plan.Function)
		if !ok || !found || provider.Generic || call.Qualifier != "" || call.Shorthand || call.hasReceiver() || len(call.SelectorTypes) != 0 || len(call.Arguments) != 2 || len(op.Uses) != 2 {
			return false
		}
		needed := OperationRequirement{Name: call.Name, Result: result, Effect: EffectPure}
		for i, u := range op.Uses {
			if u.Parameter < 0 || u.Parameter >= len(slots) || u.Definition != 0 || call.Arguments[i].Name != "" || call.Arguments[i].Ordinal != nil {
				return false
			}
			if u.Parameter == 0 {
				if call.Arguments[i].IntegerLiteral == nil {
					return false
				}
				needed.appendArgument(call.Arguments[i])
			} else {
				needed.appendArgument(CallArgument{Type: slots[u.Parameter]})
			}
		}
		if !slices.Contains(needed.Parameters, binder) {
			return result == f.Result
		}
		return matches(needed, op)
	}
	cond := l.Condition.Operations[0]
	if slots[base+l.Result] != f.Result || !binary(cond, cond.Result) {
		return false
	}
	for i, r := range l.Step {
		if len(r.Operations) != 1 || !binary(r.Operations[0], slots[base+i]) {
			return false
		}
	}
	return true
}
