package ir

import (
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

func (types TypeTable) arrayBinder(formal Type, fn Function) (Type, bool) {
	return IndexedProgram{Types: types}.arrayBinder(formal, fn)
}

// Only a direct, declaration-owned element binder is a pattern here. Do not
// treat an arbitrary unresolved array (or a foreign binder) as a wildcard.
func (p IndexedProgram) arrayBinder(formal Type, fn Function) (Type, bool) {
	if formal.Kind != TypeArray {
		return Type{}, false
	}
	elem, ok := p.findType(formal.Element)
	return elem, ok && elem.Kind == TypeGenericParameter && elem.Declaration == fn.Declaration
}

func (p IndexedProgram) hasArrayBinder(fn Function) bool {
	if !fn.Generic {
		return false
	}
	for _, param := range fn.Parameters {
		formal, _ := p.findType(param.Type)
		if _, ok := p.arrayBinder(formal, fn); ok {
			return true
		}
	}
	return false
}

func (p IndexedProgram) visibleArrayGeneric(call CallExpr) bool {
	for position := range p.visibleFunctions(call) {
		if p.hasArrayBinder(p.functionAt(position)) {
			return true
		}
	}
	return false
}

// A concrete local supplies a type, not an initializer to probe against []t.
// Leave visibility, ranking, explicit substitutions and contract checking to
// the ordinary resolver, just as for a typed function parameter.
func (p *IndexedProgram) recordTypedArrayCall(call CallExpr, owner Function, sources []ast.Expression, computed []bool, site *parsedCallSite) bool {
	if site != nil {
		head := call.Name
		if call.Qualifier != "" {
			head = call.Qualifier
		}
		_, local := site.locals[head]
		_, outer := site.shadows[head]
		if local || outer || p.parameterShadowsHead(call.Scope, owner.ID, head) {
			p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(call.Origin, "PARSED_CALL_LOCAL_UNSUPPORTED", "local binding shadows call head "+head))
			return true
		}
	}
	trial := p.arrayProbe()
	trial.Types = slices.Clip(trial.Types)
	call.Arguments = slices.Clone(call.Arguments)
	for i, source := range sources {
		if source == nil {
			continue
		}
		arg := &call.Arguments[i]
		if computed[i] {
			key := parsedFunctionOriginNode(source, p.SourceFiles).Primary.Start
			local := owner.arrayLocal(key)
			if local == nil {
				return false
			}
			var operand ArrayOperand
			arg.Type, operand = local.operand(owner.ID)
			arg.Array = &operand
			continue
		}
		shift, ok := source.(*ast.MulDivExpression)
		if !ok || site == nil {
			return false
		}
		builder := arrayBuilder{p: &trial, owner: owner, scope: call.Scope, cache: arrayConstructors{}, add: trial.callBodyAllocator()}
		id, init, d := builder.buildShift(shift, site.locals, site.arrayScope)
		if d != nil {
			p.Diagnostics = append(p.Diagnostics, *d)
			return true
		}
		arg.Type = id
		arg.Array = &ArrayOperand{Owner: owner.ID, Init: init, ShiftSite: init.Origin.Primary}
	}
	if site != nil {
		if _, ctor := trial.constructorTarget(call); !ctor && len(trial.FindCallCandidates(call)) != 1 {
			p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(call.Origin, "ARRAY_TYPE_MISMATCH", "expected a unique applicable array consumer"))
			return true
		}
		return p.publishArrayCall(&trial, call, owner.ID, *site)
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
	hasBinder := false
	for position := range b.p.visibleFunctions(call) {
		fn := b.p.functionAt(position)
		if !fn.Generic && !fn.Any {
			return false
		}
		hasBinder = hasBinder || b.p.hasArrayBinder(fn)
	}
	return hasBinder
}
