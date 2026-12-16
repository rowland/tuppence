package ir

import (
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

// Only a direct, declaration-owned element binder is a pattern here. Do not
// treat an arbitrary unresolved array (or a foreign binder) as a wildcard.
func (types TypeTable) arrayBinder(formal Type, fn Function) (Type, bool) {
	if formal.Kind != TypeArray {
		return Type{}, false
	}
	elem, ok := types.Find(formal.Element)
	return elem, ok && elem.Kind == TypeGenericParameter && elem.Declaration == fn.Declaration
}

func (p IndexedProgram) hasArrayBinder(fn Function) bool {
	if !fn.Generic {
		return false
	}
	for _, param := range fn.Parameters {
		formal, _ := p.Types.Find(param.Type)
		if _, ok := p.Types.arrayBinder(formal, fn); ok {
			return true
		}
	}
	return false
}

func (p IndexedProgram) visibleArrayGeneric(call CallExpr) bool {
	for _, fn := range p.Functions {
		if !fn.Generic {
			continue
		}
		decl, ok := p.Declarations.Find(fn.Declaration)
		if !ok {
			continue
		}
		if _, visible := p.callVisibilityDistance(call, decl); visible && p.hasArrayBinder(fn) {
			return true
		}
	}
	return false
}

// A concrete local supplies a type, not an initializer to probe against []t.
// Leave visibility, ranking, explicit substitutions and contract checking to
// the ordinary resolver, just as for a typed function parameter.
func (p *IndexedProgram) recordTypedArrayCall(call CallExpr, owner Function, sources []ast.Expression, computed []bool) bool {
	if !p.visibleArrayGeneric(call) {
		return false
	}
	call.Arguments = slices.Clone(call.Arguments)
	for i, source := range sources {
		if source == nil {
			continue
		}
		if !computed[i] {
			return false
		}
		key := parsedFunctionOriginNode(source, p.SourceFiles).Primary.Start
		local := owner.arrayLocal(key)
		if local == nil {
			return false
		}
		call.Arguments[i].Type = local.Type
		call.Arguments[i].Array = &ArrayOperand{Owner: owner.ID, Local: key}
	}
	call.ID = p.nextCallExprID()
	return p.recordCallExpr(call, nil, nil)
}

// A generic-only use supplies no concrete element context. Let a computed
// initializer acquire its own type unless another consumer constrains it.
// Never preempt a concrete overload that could supply such a context.
func (b arrayBuilder) genericArrayUse(node *ast.FunctionCall) bool {
	qualifier, name, ok := parsedCallExpressionHead(node.Function)
	if !ok {
		return false
	}
	call := CallExpr{Scope: b.scope, Name: name, Qualifier: qualifier}
	if !b.p.visibleArrayGeneric(call) {
		return false
	}
	for _, fn := range b.p.Functions {
		if fn.Generic || fn.Any {
			continue
		}
		decl, ok := b.p.Declarations.Find(fn.Declaration)
		if !ok {
			continue
		}
		if _, visible := b.p.callVisibilityDistance(call, decl); visible {
			return false
		}
	}
	return true
}
