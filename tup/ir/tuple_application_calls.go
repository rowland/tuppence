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
func (p *IndexedProgram) recordTupleConstructor(scope ScopeID, node *ast.TypeConstructorCall, enclosing FunctionID, direct bool) bool {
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
	args, curry, ok := p.parsedCallArgumentsFromAST(scope, origin, node.Arguments, enclosing)
	if !ok || curry || node.FunctionBlock != nil {
		return reject("expected complete constructor arguments")
	}
	call := CallExpr{ID: p.nextCallExprID(), Name: name, Scope: scope, Origin: origin, Arguments: args}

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
	if direct && owner.Result.Valid() {
		result, _ := p.Types.Find(owner.Result)
		if a := result.Application; a != nil && a.Base == id {
			for i, actual := range a.Arguments {
				if slots[i] != 0 && slots[i] != actual {
					return reject("type arguments conflict with result type")
				}
				slots[i] = actual
			}
		} else if result.Kind != TypeAny && result.Kind != TypeUnion && result.Kind != TypeNilable {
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
				if slots[slot] != 0 && slots[slot] != arg.Type {
					return false
				}
				slots[slot] = arg.Type
			} else if defaults && slots[slot] == 0 {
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
	p.publishBodyTuples(*b.extra)
	result, _ := p.Types.Find(call.Constructed)
	fn, ok := p.functionByDeclaration(result.DefaultConstructor)
	if ok {
		mapCallArgumentSlots(call, fn.Parameters, func(arg CallArgument, i int) bool {
			if arg.Literal.Valid() {
				p.ensureStorageConstructor(fn.Parameters[i].Type)
			}
			return true
		})
	}
	if !ok || !p.tupleArgumentsMatch(call, fn) {
		return reject("arguments do not match specialized fields")
	}
	p.recordCallExpr(call, nil, nil)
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
		p.installAppliedConstructors()
		if p.index == nil {
			p.assignGeneratedConstructorOverloadSelectors()
		}
	}
}
