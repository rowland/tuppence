package ir

import (
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

func (p IndexedProgram) tupleArgumentsMatch(call CallExpr, fn Function) bool {
	return matchCallArguments(call, fn.Parameters, func(arg CallArgument, param FunctionParameter) bool {
		return p.argumentMatchesParameter(arg, param, fn, call.Scope)
	})
}

// Resolve only the template owner. Explicit new selectors are overload
// selectors, not type arguments on a shorthand constructor.
type tupleHead struct {
	name  string
	base  Type
	head  ast.Node
	args  *ast.FunctionArguments
	types *ast.FunctionParameterTypes
}

func (p IndexedProgram) tupleHead(scope ScopeID, expr ast.Expression) (tupleHead, bool) {
	var h tupleHead
	var name string
	switch n := expr.(type) {
	case *ast.TypeConstructorCall:
		q, v, ok := parsedTypeConstructorHead(n.TypeReference)
		if !ok || q != "" {
			return h, false
		}
		name = v
		h.head = n.TypeReference
		h.args = n.Arguments
		h.types = n.ParameterTypes
	case *ast.FunctionCall:
		m, ok := n.Function.(*ast.MemberAccess)
		if !ok || parsedBareName(m.Member) != "new" || n.ParameterTypes != nil || n.FunctionBlock != nil {
			return h, false
		}
		if ref, ok := m.Object.(*ast.TypeReference); ok && ref != nil && len(ref.Identifiers) > 0 {
			return h, false
		}
		name, ok = parsedCallTypeOwnerQualifier(m.Object)
		if !ok {
			return h, false
		}
		h.head = m.Object
		h.args = n.Arguments
	default:
		return h, false
	}
	id, ok := p.ResolveTypeName(scope, name)
	if !ok {
		return h, false
	}
	h.name = name
	h.base, _ = p.findType(id)
	return h, h.base.Template != nil
}

// Collect explicit arguments and result context first. Typed fields constrain
// the remaining slots before any literal is allowed to choose a default.
func (p *IndexedProgram) recordTupleConstructor(scope ScopeID, enclosing FunctionID, site parsedCallSite) bool {
	h, ok := p.tupleHead(scope, site.expr)
	if !ok {
		return false
	}
	id, name, t := h.base.ID, h.name, h.base.Template
	origin := parsedFunctionOriginNode(h.head, p.SourceFiles)
	reject := func(reason string) bool {
		p.Diagnostics = append(p.Diagnostics, *tupleError(origin, "TUPLE_CONSTRUCTOR_ARGUMENTS", "%s: %s", name, reason))
		return true
	}
	// The head locates diagnostics and first use. A producer edge needs the
	// whole expression span, both for containment and for its own consumer.
	span := parsedFunctionOriginNode(site.expr, p.SourceFiles)
	args, curry, ok := lowerArguments(h.args, func(expr ast.Expression) (CallArgument, bool) {
		if v, ok := site.transferred[expr]; ok {
			return CallArgument{Type: v}, true
		}
		if local, ok := site.templates[parsedBareName(expr)]; ok && local.computedFor(enclosing) {
			return CallArgument{Type: local.computed}, true
		}
		if nestedBodyCall(expr) {
			if linked, ok := p.nestedCallArgument(scope, expr, true); ok {
				return linked, true
			}
		}
		return p.parsedCallArgumentFromExpression(scope, origin, expr, enclosing)
	})
	if p.argumentDomain(args) == pendingErrors {
		if node, short := site.expr.(*ast.TypeConstructorCall); short && h.types != nil {
			if _, d := p.overloadSelectorsForASTTypeConstructor(scope, node, p.SourceFiles); d != nil {
				p.Diagnostics = append(p.Diagnostics, *d)
			}
		}
		if !p.suspendOpenArgument(site, args) {
			site.suspend()
		}
		return true
	}
	if node, short := site.expr.(*ast.TypeConstructorCall); !ok || curry || short && node.FunctionBlock != nil {
		return reject("expected complete constructor arguments")
	}
	call := CallExpr{ID: p.nextCallExprID(), Name: name, Scope: scope, Origin: span, Arguments: args}

	slots := make([]TypeID, len(t.Parameters))
	if h.types != nil {
		if len(h.types.Parameters) != len(slots) {
			return reject("wrong number of type arguments")
		}
		for i, a := range h.types.Parameters {
			ref, ok := a.(*ast.TypeReference)
			if !ok {
				return reject("expected a named type argument")
			}
			v, ok := p.parsedCallArgumentTypeFromTypeReference(scope, origin, ref)
			if !ok || !p.validTypeForGenericOwner(v, 0, map[TypeID]bool{}, false) {
				return reject("unknown or non-concrete type argument")
			}
			slots[i] = v
		}
	}
	owner, _ := p.Functions.Find(enclosing)
	if site.direct && owner.Result.Valid() {
		result, _ := p.Types.Find(owner.Result)
		if a := result.Application; a != nil && a.Base == id {
			for i, actual := range a.Arguments {
				if !p.bindArgumentType(slots, i, actual) {
					return reject("type arguments conflict with result type")
				}
			}
		} else if result.Kind != TypeAny && result.Kind != TypeUnion {
			return reject("constructor does not match result type")
		}
	}
	params := make([]FunctionParameter, len(t.Fields))
	for i, f := range t.Fields {
		params[i].Name = f.Name
	}
	for _, defaults := range []bool{false, true} {
		if !mapCallArgumentSlots(call, params, func(arg CallArgument, i int) bool {
			field := t.Fields[i]
			slot := slices.Index(t.Parameters, field.Type)
			if slot < 0 {
				return true
			}
			if arg.Type.Valid() {
				return p.bindArgumentType(slots, slot, arg.Type)
			}
			if defaults && slots[slot] == 0 {
				v, ok := p.defaultLiteralType(scope, arg)
				if !ok {
					return false
				}
				slots[slot] = v
			}
			return true
		}) {
			return reject("wrong field names, count or conflicting types")
		}
	}
	for _, v := range slots {
		if !p.validTypeForGenericOwner(v, 0, map[TypeID]bool{}, false) {
			return reject("cannot infer concrete type arguments")
		}
	}
	b := p.bodyTupleBuilder()
	call.Constructed = b.apply(id, slots, origin, 0)
	if b.err != nil {
		p.Diagnostics = append(p.Diagnostics, *b.err)
		return true
	}
	if p.commitTupleCall(call, *b.extra, origin) && site.transferValue {
		site.recordResult(call.ID, true)
	}
	return true // recognized, including rejected constructions
}

// The builder owns its tables. Until recordCallExpr accepts the call, only
// the private suffix and the constructor delta are writable. Recording a
// constructed call does not request a second result from installCallResult.
func (p *IndexedProgram) commitTupleCall(call CallExpr, extra TypeTable, head Origin) bool {
	trial := *p
	trial.delta = p.constructorSuffix(extra)
	// Sibling trials can append at the same offset. A top-level commit
	// instead consumes the builder's spare capacity without copying its prefix.
	if p.delta != nil {
		trial.Calls = slices.Clip(p.Calls)
		trial.Diagnostics = slices.Clip(p.Diagnostics)
	}
	if len(extra) > 0 {
		trial.installAppliedConstructors(extra)
	}
	result, _ := trial.findType(call.Constructed)
	fn, ok := trial.functionByDeclaration(result.DefaultConstructor)
	if ok {
		trial.provideCallLiterals(call, fn.Parameters)
	}
	if !ok || !trial.tupleArgumentsMatch(call, fn) {
		p.Diagnostics = append(trial.Diagnostics, *tupleError(head, "TUPLE_CONSTRUCTOR_ARGUMENTS", "%s: arguments do not match specialized fields", call.Name))
		return false
	}
	if !trial.recordCallExpr(call, nil, nil) {
		p.Diagnostics = trial.Diagnostics
		return false
	}
	trial.Types = append(trial.Types, extra...)
	trial.delta.types = nil
	p.publishProbe(trial)
	return true
}

// Constructors and selected call results share the same staging area and
// ID allocation policy. Publish only after the entire application succeeds.
func (p IndexedProgram) bodyTupleBuilder() *tupleBuilder {
	var extra TypeTable
	next := TypeID(0x75000000)
	b := tupleBuilder{base: p.Types, extra: &extra, add: func(v Type) TypeID {
		for {
			if _, ok := p.Types.Find(next); !ok {
				break
			}
			next++
		}
		v.ID = next
		next++
		extra = append(extra, v)
		return v.ID
	}}
	return &b
}
func (p *IndexedProgram) publishBodyTuples(extra TypeTable) {
	if len(extra) > 0 {
		p.Types = append(p.Types, extra...)
		p.indexBodyTypes()
		p.installAppliedConstructors(p.Types[len(p.Types)-len(extra):])
	}
}
