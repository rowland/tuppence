package ir

import (
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

// IndexedCallee keeps the lookup distinct from the subsequent indirect call.
// Key is the source spelling; KeyArgument retains typed or literal facts.
type IndexedCallee struct {
	Owner       FunctionID
	Array       TypeID
	Key         string
	KeyIsName   bool
	KeyArgument CallArgument
	Element     TypeID
	Result      TypeID
}

// contextualBracketCall handles the overlap between selectors and indices.
// Ordinary concrete selectors stay on the existing overload-resolution path.
func (p IndexedProgram) contextualBracketCall(scope ScopeID, origin Origin, node *ast.FunctionCall, owner FunctionID) (CallExpr, *Diagnostic, bool) {
	var call CallExpr
	base := node.Function
	var key ast.Expression
	id := node.BracketIdentifier()
	if id != nil {
		key = id
	} else if indexed, ok := base.(*ast.IndexedAccess); ok && node.ParameterTypes == nil {
		base, key = indexed.Object, indexed.Index
	} else {
		return call, nil, false
	}
	if o := parsedFunctionOriginNode(key, p.SourceFiles); o.Valid() {
		origin = o
	}
	fail := func(code, msg string) (CallExpr, *Diagnostic, bool) {
		d := parsedCallDiagnostic(origin, code, msg)
		return call, &d, true
	}
	qualifier, name, ok := parsedCallExpressionHead(base)
	if !ok {
		return fail("INDEXED_CALL_HEAD", "unsupported indexed call receiver")
	}
	call = CallExpr{Scope: scope, Qualifier: qualifier, Name: name, Origin: origin}
	fn, _ := p.Functions.Find(owner)
	var selector TypeID
	if id != nil && fn.Generic {
		for _, term := range p.Types {
			if term.Kind == TypeGenericParameter && term.Declaration == fn.Declaration && term.Name == id.Name {
				selector = term.ID
				break
			}
		}
	}
	var array Type
	if qualifier == "" {
		if receiver, found := p.parsedCallArgumentFromIdentifier(scope, origin, name, owner); found {
			array, _ = p.Types.Find(receiver.Type)
		}
	}
	if array.Kind != TypeArray && !selector.Valid() && id != nil {
		return call, nil, false
	}
	args, curry, ok := p.parsedCallArgumentsFromAST(scope, origin, node.Arguments, owner)
	if !ok || node.FunctionBlock != nil {
		return fail("INDEXED_CALL_ARGUMENTS", "unsupported bracket call arguments")
	}
	call.Arguments, call.Curry = args, curry

	if selector.Valid() {
		// Do not diagnose two interpretations until both have matched concrete arguments.
		for _, candidate := range p.Functions {
			decl, ok := p.Declarations.Find(candidate.Declaration)
			if !ok {
				continue
			}
			if _, visible := p.callVisibilityDistance(call, decl); visible {
				call.DeferredOwner = owner
				call.SelectorTypes = []TypeID{selector}
				break
			}
		}
	}
	if array.Kind != TypeArray {
		if call.DeferredOwner.Valid() {
			return call, nil, true
		}
		if selector.Valid() {
			return fail("OVERLOAD_CALL_UNRESOLVED", "no visible function for bracket selector")
		}
		return fail("INDEXED_CALL_HEAD", "expected an array of functions")
	}
	arg, ok := p.parsedCallArgumentFromExpression(scope, origin, key, owner)
	element, _ := p.Types.Find(array.Element)
	if element.Callable != nil && ok {
		call.Indexed = &IndexedCallee{Owner: owner, Array: array.ID, Element: element.ID, Key: key.String(), KeyIsName: parsedCallArgumentValueName(key) != "", KeyArgument: arg, Result: element.Callable.Result}
		diag := p.checkIndexedCall(call)
		if diag == nil || !call.DeferredOwner.Valid() {
			return call, diag, true
		}
		call.Indexed = nil
	}
	if call.DeferredOwner.Valid() {
		return call, nil, true
	}
	if !ok {
		return fail("INDEXED_CALL_KEY", "cannot determine array index type")
	}
	return fail("INDEXED_CALL_NOT_CALLABLE", "array element is not a function")
}

func (p IndexedProgram) checkIndexedCall(call CallExpr) *Diagnostic {
	bad := func(code, msg string) *Diagnostic { d := parsedCallDiagnostic(call.Origin, code, msg); return &d }
	c := call.Indexed
	owner, ok := p.Functions.Find(c.Owner)
	receiver, found := p.parsedCallArgumentFromIdentifier(call.Scope, call.Origin, call.Name, c.Owner)
	array, arrayOK := p.Types.Find(c.Array)
	elem, elemOK := p.Types.Find(c.Element)
	if !ok || !found || receiver.Type != c.Array || !arrayOK || array.Kind != TypeArray || array.Element != c.Element || !elemOK || elem.Callable == nil || elem.Callable.Result != c.Result {
		return bad("INDEXED_CALL_NOT_CALLABLE", "expected an array of functions")
	}
	key := c.KeyArgument
	if c.Key == "" || !key.Valid() {
		return bad("INDEXED_CALL_KEY", "invalid index")
	}
	// Bare names must still denote the recorded key in the owner's scope.
	if c.KeyIsName {
		resolved, found := p.parsedCallArgumentFromIdentifier(call.Scope, call.Origin, c.Key, c.Owner)
		if !found || !key.Type.Valid() || resolved.Type != key.Type {
			return bad("INDEXED_CALL_KEY", "unknown array index")
		}
	}
	if key.Literal != LiteralInteger {
		typ, ok := p.Types.Find(key.Type)
		if !ok || typ.Representation < StorageI8 || typ.Representation > StorageU64 {
			return bad("INDEXED_CALL_KEY", "array index must be an integer")
		}
	}
	sig := elem.Callable
	if owner.Effect == EffectPure && sig.Effect == Effectful {
		return bad("INDEXED_CALL_EFFECT", "pure function cannot invoke an effectful array element")
	}
	if !matchCallArguments(call, sig.Parameters, func(a CallArgument, param FunctionParameter) bool {
		return p.argumentMatchesParameter(a, param, Function{}, call.Scope)
	}) {
		return bad("INDEXED_CALL_ARGUMENTS", "arguments do not match the indexed function signature")
	}
	return nil
}

// ResolveBracketCall substitutes direct generic terms at specialization time.
// Lookup stays in the original scope and the generic body remains immutable.
func (p IndexedProgram) ResolveBracketCall(site CallExpr, bindings GenericCallBindings) (CallExpr, *Diagnostic) {
	fail := func(code, msg string) (CallExpr, *Diagnostic) {
		d := parsedCallDiagnostic(site.Origin, code, msg)
		return CallExpr{}, &d
	}
	fn, ok := p.Functions.Find(site.DeferredOwner)
	if !ok || !fn.Generic || len(site.SelectorTypes) != 1 || bindings.Deferred || len(bindings.TypeArguments) != len(fn.GenericParameters) {
		return fail("BRACKET_BINDINGS_REQUIRED", "expected complete generic bindings")
	}
	substitute := func(id TypeID) TypeID {
		term, ok := p.Types.Find(id)
		if !ok || term.Kind != TypeGenericParameter {
			return id
		}
		i := slices.Index(fn.GenericParameters, term.Name)
		if i < 0 || term.Declaration != fn.Declaration {
			return 0
		}
		return bindings.TypeArguments[i]
	}
	for _, id := range bindings.TypeArguments {
		if !p.validTypeForGenericOwner(id, 0, map[TypeID]bool{}, false) {
			return fail("BRACKET_BINDINGS_REQUIRED", "expected concrete type arguments")
		}
	}
	call := site
	call.DeferredOwner = 0
	call.Indexed = nil
	call.SelectorTypes = []TypeID{substitute(site.SelectorTypes[0])}
	call.Arguments = slices.Clone(site.Arguments)
	for i := range call.Arguments {
		call.Arguments[i].Type = substitute(call.Arguments[i].Type)
	}
	result := p.FindCallCandidatesWithResolution(call)
	if site.Indexed != nil {
		if len(result.Functions) > 0 {
			return fail("BRACKET_CALL_AMBIGUOUS", "both a selector and an indexed function match; use (f[t])(x) to force indexing")
		}
		call.Indexed = site.Indexed
		call.SelectorTypes = nil
		return call, nil
	}
	if result.OverloadAmbiguity != nil {
		return CallExpr{}, result.OverloadAmbiguity
	}
	if len(result.Functions) == 0 {
		return fail("OVERLOAD_CALL_UNRESOLVED", "no overload matches the specialized selector")
	}
	return call, nil
}
