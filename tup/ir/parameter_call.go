package ir

import "github.com/rowland/tuppence/tup/ast"

// ParameterCallee identifies the reference (including context) by its
// lexical owner and slot. Its eventual code address is not known here.
type ParameterCallee struct {
	Owner        FunctionID
	Position     int
	Type, Result TypeID
}

func (p IndexedProgram) parameterCallee(owner FunctionID, name string) (ParameterCallee, bool) {
	fn, ok := p.Functions.Find(owner)
	if !ok || fn.Generic {
		return ParameterCallee{}, false
	}
	i := namedParameterIndex(fn.Parameters, name)
	if i < 0 {
		return ParameterCallee{}, false
	}
	t, ok := p.Types.Find(fn.Parameters[i].bindingType())
	if !ok || t.Callable == nil {
		return ParameterCallee{}, false
	}
	return ParameterCallee{Owner: owner, Position: i, Type: t.ID, Result: t.Callable.Result}, true
}

// ResolveParameterCall returns an argument plan with no direct FunctionID.
func (p IndexedProgram) ResolveParameterCall(call CallExpr) (ResolvedCallPlan, bool) {
	var none ResolvedCallPlan
	c := call.Indirect
	if c == nil || !call.Valid() {
		return none, false
	}
	expected, ok := p.parameterCallee(c.Owner, call.Name)
	if !ok || *c != expected {
		return none, false
	}
	owner, _ := p.Functions.Find(c.Owner)
	if !owner.Origin.Primary.contains(call.Origin.Primary) {
		return none, false
	}
	decl, _ := p.Declarations.Find(owner.Declaration)
	scope := decl.Scope
	if body, ok := p.functionBodyScope(owner.ID); ok {
		scope = body
	}
	if call.Scope != scope {
		return none, false
	}
	t, _ := p.Types.Find(c.Type)
	sig := t.Callable
	if owner.Effect == EffectPure && sig.Effect == Effectful {
		return none, false
	}
	fn := Function{Parameters: sig.Parameters, Result: sig.Result, Effect: sig.Effect}
	if !callMatchesFunction(p, call, fn) {
		return none, false
	}
	return p.planArguments(call, fn, genericArgumentMatch{})
}

func (p *IndexedProgram) recordParameterCall(call CallExpr, ownerID FunctionID, node *ast.FunctionCall, tail bool) bool {
	callee, ok := p.parameterCallee(ownerID, call.Name)
	if !ok {
		return false
	}
	fail := func(code, msg string) bool {
		p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(call.Origin, code, msg))
		return true
	}
	owner, _ := p.Functions.Find(ownerID)
	typ, _ := p.Types.Find(callee.Type)
	if owner.Effect == EffectPure && typ.Callable.Effect == Effectful {
		return fail("CALLABLE_EFFECT", "a pure function cannot invoke an effectful parameter")
	}
	args, curry, valid := p.parsedCallArgumentsFromAST(call.Scope, call.Origin, node.Arguments, ownerID)
	if !valid && p.diagnosedChild(call.Origin) {
		return true
	}
	if !valid || curry || node.FunctionBlock != nil || node.ParameterTypes != nil {
		return fail("CALLABLE_ARGUMENTS", "expected a complete invocation of the callable parameter")
	}
	call.ID, call.Indirect, call.Arguments = p.nextCallExprID(), &callee, args
	trial := p.constructorProbe()
	trial.provideCallLiterals(call, typ.Callable.Parameters)
	if _, ok := trial.ResolveParameterCall(call); !ok {
		return fail("CALLABLE_ARGUMENTS", "arguments do not match the callable parameter signature")
	}
	if tail && owner.Result.Valid() && !trial.arrayAccepts(owner.Result, callee.Result) && !trial.sameArrayShape(owner.Result, callee.Result) {
		return fail("CALLABLE_RESULT", "callable result does not match the enclosing function result")
	}
	trial.Calls = append(trial.Calls, call)
	*p = trial
	return true
}

func (p *IndexedProgram) provideCallLiterals(call CallExpr, parameters []FunctionParameter) {
	mapCallArgumentSlots(call, parameters, func(arg CallArgument, i int) bool {
		if arg.Literal.Valid() {
			p.ensureStorageConstructor(parameters[i].Type)
		}
		return true
	})
}
