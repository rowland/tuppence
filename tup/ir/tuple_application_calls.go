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

// Collect explicit arguments and result context first. Typed fields constrain
// the remaining slots before any literal is allowed to choose a default.
func (p *IndexedProgram) recordTupleConstructor(scope ScopeID, node *ast.TypeConstructorCall, enclosing FunctionID, site parsedCallSite) bool {
	qualifier, name, ok := parsedTypeConstructorHead(node.TypeReference)
	if !ok || qualifier != "" {
		return false
	}
	id, ok := p.ResolveTypeName(scope, name)
	if !ok {
		return false
	}
	base, _ := p.Types.Find(id)
	t := base.Template
	if t == nil {
		return false
	}
	origin := parsedFunctionOriginNode(node.TypeReference, p.SourceFiles)
	reject := func(reason string) bool {
		p.Diagnostics = append(p.Diagnostics, *tupleError(origin, "TUPLE_CONSTRUCTOR_ARGUMENTS", "%s: %s", name, reason))
		return true
	}
	// The head locates diagnostics and first use. A producer edge needs the
	// whole expression span, both for containment and for its own consumer.
	span := parsedFunctionOriginNode(node, p.SourceFiles)
	args, curry, ok := lowerArguments(node.Arguments, func(expr ast.Expression) (CallArgument, bool) {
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
		if _, d := p.overloadSelectorsForASTTypeConstructor(scope, node, p.SourceFiles); d != nil {
			p.Diagnostics = append(p.Diagnostics, *d)
		}
		site.suspend()
		return true
	}
	if !ok || curry || node.FunctionBlock != nil {
		return reject("expected complete constructor arguments")
	}
	call := CallExpr{ID: p.nextCallExprID(), Name: name, Scope: scope, Origin: span, Arguments: args}

	slots := make([]TypeID, len(t.Parameters))
	if node.ParameterTypes != nil {
		if len(node.ParameterTypes.Parameters) != len(slots) {
			return reject("wrong number of type arguments")
		}
		for i, a := range node.ParameterTypes.Parameters {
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
	p.commitTupleCall(call, *b.extra, origin)
	return true // recognized, including rejected constructions
}

// The builder owns its tables. Until recordCallExpr accepts the call, only
// the private suffix and the constructor delta are writable. Recording a
// constructed call does not request a second result from installCallResult.
func (p *IndexedProgram) commitTupleCall(call CallExpr, extra TypeTable, head Origin) {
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
		return
	}
	if !trial.recordCallExpr(call, nil, nil) {
		p.Diagnostics = trial.Diagnostics
		return
	}
	trial.Types = append(trial.Types, extra...)
	trial.delta.types = nil
	p.publishProbe(trial)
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
