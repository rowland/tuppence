package ir

import (
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

func sameCallback(a, b *CallableSignature) bool {
	return a != nil && b != nil && a.Result == b.Result && a.Effect == b.Effect && slices.Equal(a.Parameters, b.Parameters)
}

// Collect all references before resolving any part of the signature.
func inlineCallableSpec(fn *ast.FunctionType, scope ScopeID, files SourceFileTable, origin Origin) (pendingFunctionType, bool) {
	if fn == nil || fn.ReturnType == nil {
		return pendingFunctionType{}, false
	}
	s := &pendingFunctionStructured{kind: TypeCallable, effect: EffectPure, origin: origin}
	if fn.HasSideEffects {
		s.effect = Effectful
	}
	for _, arg := range fn.Parameters {
		name, node := parsedFunctionParameter(arg)
		spec, ok := parsedFunctionTypeSpec(node, scope, files)
		if !ok || isRestFormal(arg) || spec.ref == nil || name != "" && slices.Contains(s.elementNames, name) {
			return pendingFunctionType{}, false
		}
		s.members = append(s.members, spec)
		s.elementNames = append(s.elementNames, name)
	}
	result, ok := parsedFunctionTypeSpec(fn.ReturnType, scope, files)
	if !ok || result.ref == nil {
		return pendingFunctionType{}, false
	}
	s.members = append(s.members, result)
	return pendingFunctionType{structured: s}, true
}

// A concrete declaration reference or a checked scalar specialization.
type CallbackValue struct {
	Expression *ScalarSpecialization
	Function   FunctionID
	Name       string
}

func (c CallbackValue) valid() bool {
	if c.Expression != nil {
		return !c.Function.Valid() && len(c.Expression.Body) > 0 && (c.Name != "") == c.Expression.Definition.Valid()
	}
	return c.Function.Valid() && c.Name != ""
}

func (p IndexedProgram) callbackFunction(scope ScopeID, name string, sig *CallableSignature) FunctionID {
	var winner FunctionID
	best := int(^uint(0) >> 1)
	for _, fn := range p.Functions {
		if fn.Generic || fn.Any || fn.hasRest() || fn.Result != sig.Result || fn.Effect != sig.Effect || !sameParameterTypes(fn.Parameters, sig.Parameters) {
			continue
		}
		decl, ok := p.Declarations.Find(fn.Declaration)
		if !ok {
			continue
		}
		distance, ok := p.functionVisibilityDistance(scope, name, decl)
		if !ok || distance > best {
			continue
		}
		if distance == best {
			winner = 0
			continue
		}
		best = distance
		winner = fn.ID
	}
	return winner
}

func (p IndexedProgram) validCallback(call CallExpr, a CallArgument) bool {
	typ, ok := p.Types.Find(a.Type)
	c := a.Callback
	if !ok || typ.Callable == nil || c == nil || !c.valid() {
		return false
	}
	sig := typ.Callable
	if c.Function.Valid() {
		return p.callbackFunction(call.Scope, c.Name, sig) == c.Function
	}
	return p.validSpecialization(call, sig, c)
}
