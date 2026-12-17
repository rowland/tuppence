package ir

import (
	"fmt"
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

// ScalarSpecialization is keyed by a named definition or by (owner, site)
// for an anonymous definition, plus canonical type arguments. No parser
// nodes, open type terms or captured values are part of that key.
type ScalarSpecialization struct {
	Owner, Definition FunctionID
	Site              Origin
	Parameters        []string
	Fields            []string // Aliases by logical slot for a single destructured tuple.
	TypeArguments     []TypeID
	CaptureSites      []Span // Ordered version identities fixed at closure formation, independent of replay.
	Captures          []ScalarStatement
	Flow              []ScalarStatement
	Body              []ArrayStep
}

// Build anonymous formals only in a temporary signature table. Their
// declaration is never installed in ordinary name lookup.
func (p IndexedProgram) anonymousSignature(e *ScalarSpecialization) (IndexedProgram, Function) {
	fn := Function{Declaration: nextDeclarationID(p.Declarations), Generic: true, ResultPending: true, Effect: EffectPure, Origin: e.Site}
	allocate := signatureTypeAllocator(p.Types)
	p.Types = slices.Clip(p.Types)
	for i, name := range e.Parameters {
		term := Type{ID: allocate(), Kind: TypeGenericParameter, Name: fmt.Sprintf("arg%d", i), Declaration: fn.Declaration, Origin: e.Site}
		p.Types = append(p.Types, term)
		fn.GenericParameters = append(fn.GenericParameters, term.Name)
		fn.Parameters = append(fn.Parameters, FunctionParameter{Name: name, Type: term.ID})
	}
	return p, fn
}

// Bind the expected inputs exactly like a call of the generic definition.
func (p IndexedProgram) bindScalar(fn Function, sig *CallableSignature, scope ScopeID) ([]TypeID, bool) {
	if !fn.Generic || fn.Effect != sig.Effect || fn.hasRest() || len(fn.Parameters) != len(sig.Parameters) || len(fn.FieldRequirements) != 0 || len(fn.OpenCalls) != 0 {
		return nil, false
	}
	call := CallExpr{Scope: scope, Origin: fn.Origin}
	for _, param := range sig.Parameters {
		call.Arguments = append(call.Arguments, CallArgument{Type: param.Type})
	}
	m, ok := p.matchGenericCallArguments(call, fn)
	if !ok || m.bindings().Deferred {
		return nil, false
	}
	if !fn.ResultPending {
		result := fn.Result
		if t, found := p.Types.Find(result); found && t.Kind == TypeGenericParameter {
			slot := slices.Index(fn.GenericParameters, t.Name)
			if slot < 0 || t.Declaration != fn.Declaration {
				return nil, false
			}
			result = m.TypeArguments[slot]
		}
		if result != sig.Result {
			return nil, false
		}
	}
	for _, req := range fn.Requirements {
		if id, _, _ := p.checkDirectOperation(fn, req, scope, m, 0); !id.Valid() {
			return nil, false
		}
	}
	return m.TypeArguments, true
}

func (p IndexedProgram) genericReference(scope ScopeID, name string, sig *CallableSignature) FunctionID {
	var winner FunctionID
	best := int(^uint(0) >> 1)
	for _, fn := range p.Functions {
		if !fn.Generic {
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
		if _, ok := p.bindScalar(fn, sig, decl.Scope); !ok {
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

func (p *IndexedProgram) specializationChecker(call CallExpr, sig *CallableSignature, e *ScalarSpecialization) (scalarChecker, []TypeID, bool) {
	var g scalarChecker
	if !e.Site.Valid() || len(e.Parameters) != len(sig.Parameters) {
		return g, nil, false
	}
	owner, ok := p.Functions.Find(e.Owner)
	if !ok || !owner.Origin.Primary.contains(e.Site.Primary) {
		return g, nil, false
	}
	decl, ok := p.Declarations.Find(owner.Declaration)
	if !ok {
		return g, nil, false
	}
	scope := decl.Scope
	if body, found := p.functionBodyScope(owner.ID); found {
		scope = body
	}
	var captures []FunctionParameter
	env, fn := *p, owner
	if e.Definition.Valid() {
		if owner.ID != e.Definition || e.Site.Primary != owner.Origin.Primary || len(owner.Parameters) != len(e.Parameters) {
			return g, nil, false
		}
		for i, param := range owner.Parameters {
			if e.Parameters[i] != param.Name {
				return g, nil, false
			}
		}
	} else {

		if owner.Generic || scope != call.Scope || !call.Origin.Primary.contains(e.Site.Primary) {
			return g, nil, false
		}
		env, fn = p.anonymousSignature(e)
		captures = owner.Parameters
	}
	types, ok := env.bindScalar(fn, sig, scope)
	if !ok {
		return g, nil, false
	}
	inputs := make([]FunctionParameter, len(sig.Parameters))
	for i, name := range e.Parameters {
		if name != "" && name != "_" && namedParameterIndex(inputs[:i], name) >= 0 {
			return g, nil, false
		}
		inputs[i] = FunctionParameter{Name: name, Type: sig.Parameters[i].Type}
	}
	members := p.inputMembers(sig)
	fn.Parameters = slices.Clip(inputs)
	if len(e.Fields) > 0 {
		if e.Definition.Valid() || len(inputs) != 1 || inputs[0].Name != "" || len(e.Fields) != len(members) {
			return g, nil, false
		}
		for i, name := range e.Fields {
			if name == "" || name == "_" {
				continue
			}
			if namedParameterIndex(fn.Parameters, name) >= 0 {
				return g, nil, false
			}
			fn.Parameters = append(fn.Parameters, FunctionParameter{Name: name, Type: members[i].Type})
		}
	}
	for _, outer := range captures {
		if outer.Name != "" && namedParameterIndex(fn.Parameters, outer.Name) < 0 {
			fn.Parameters = append(fn.Parameters, FunctionParameter{Name: outer.Name, Type: outer.bindingType()})
		}
	}
	g = scalarChecker{arrayBuilder: arrayBuilder{p: p, scope: scope, owner: fn, cache: arrayConstructors{}}, fn: fn, inputs: inputs, members: members, fields: e.Fields}
	return g, types, true
}

func (p *IndexedProgram) specializeScalar(call CallExpr, sig *CallableSignature, e *ScalarSpecialization, body *ast.BlockBody, outer []ast.Statement) (Origin, bool) {
	if body == nil || !scalarStatements(body.Statements) || body.Expression == nil {
		return Origin{}, false
	}
	g, types, ok := p.specializationChecker(call, sig, e)
	if !ok {
		return Origin{}, false
	}
	e.TypeArguments = types
	g.locals = map[string]scalarSlot{}
	if len(outer) > 0 {
		g.capture = g.captureSource(e, outer, call.Origin.Primary.Start)
	}
	for _, stmt := range body.Statements {
		var item ScalarStatement
		if bind, name := guardAssignment(stmt); bind != nil {
			item.Name = name
			item.Site = bindingSite(bind, p.SourceFiles)
			typ := g.compile(bind.Right, e.Site, &item.Value)
			if !g.bindLocal(item, typ) {
				return item.Site, false
			}
			e.Flow = append(e.Flow, item)
			continue
		}
		path, ret := arrayGuardReturn(stmt)
		cond, ok := path[0].Conditions[0].(ast.Expression)
		if !ok {
			return Origin{}, false
		}
		item.Site = parsedFunctionOriginNode(path[0], p.SourceFiles)
		typ := g.compile(cond, item.Site, &item.Value)
		branch, ok := g.taken(typ)
		if !ok {
			return item.Site, false
		}
		if !branch.result(ret.Expression, sig.Result, item.Site, &item.Return) {
			return parsedFunctionOriginNode(ret.Expression, p.SourceFiles), false
		}
		e.Flow = append(e.Flow, item)
	}
	expr := body.Expression
	if ret, ok := expr.(*ast.ReturnExpression); ok {
		expr = ret.Expression
	}
	ok = g.result(expr, sig.Result, e.Site, &e.Body)
	e.orderCaptures()
	return parsedFunctionOriginNode(expr, p.SourceFiles), ok
}

func (p IndexedProgram) validSpecialization(call CallExpr, sig *CallableSignature, cb *CallbackValue) bool {
	e := cb.Expression
	if e.Definition.Valid() && (p.callbackFunction(call.Scope, cb.Name, sig).Valid() || p.genericReference(call.Scope, cb.Name, sig) != e.Definition) {
		return false
	}
	g, types, ok := p.specializationChecker(call, sig, e)
	return ok && slices.Equal(types, e.TypeArguments) && g.validFlow(e, sig.Result, call.Origin.Primary.Start)
}
