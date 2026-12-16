package ir

import (
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

// A generic literal is considered only after concrete overload probes fail.
// Each trial owns its structural types, constructors and argument evidence.
func (p *IndexedProgram) recordGenericArrayLiterals(call CallExpr, owner Function, sources []ast.Expression, computed []bool) bool {
	var selected *IndexedProgram
	var failure *Diagnostic
	best := int(^uint(0) >> 1)
	for _, fn := range p.Functions {
		if !p.hasArrayBinder(fn) {
			continue
		}
		decl, ok := p.Declarations.Find(fn.Declaration)
		if !ok {
			continue
		}
		distance, ok := p.callVisibilityDistance(call, decl)
		if !ok || distance >= best {
			continue
		}
		trial := p.arrayProbe()
		trial.Types = slices.Clip(trial.Types)
		trial.Calls = slices.Clip(trial.Calls)
		probe := call
		probe.ID = trial.nextCallExprID()
		probe.Arguments = slices.Clone(call.Arguments)
		d := trial.lowerGenericArrays(&probe, fn, owner, sources, computed)
		if d != nil {
			failure = d
			continue
		}
		if !trial.recordCallExpr(probe, nil, nil) {
			continue
		}
		best = distance
		selected = &trial
	}
	if selected != nil {
		*p = *selected
		return true
	}
	if failure != nil {
		p.Diagnostics = append(p.Diagnostics, *failure)
		return true
	}
	return false
}

func (p *IndexedProgram) lowerGenericArrays(call *CallExpr, fn, owner Function, sources []ast.Expression, computed []bool) *Diagnostic {
	mismatch := func() *Diagnostic {
		d := parsedCallDiagnostic(call.Origin, "GENERIC_ARRAY_MISMATCH", "arguments do not match the generic array shape or element bindings")
		return &d
	}
	var formals []Type
	if !mapCallArgumentSlots(*call, fn.Parameters, func(_ CallArgument, index int) bool {
		t, ok := p.Types.Find(fn.Parameters[index].Type)
		formals = append(formals, t)
		return ok
	}) {
		return mismatch()
	}
	add := p.callBodyAllocator()
	b := arrayBuilder{p: p, owner: owner, scope: call.Scope, add: add, cache: arrayConstructors{}}
	bindings := genericArgumentMatch{TypeArguments: make([]TypeID, len(fn.GenericParameters))}
	if len(call.SelectorTypes) > 0 && len(call.SelectorTypes) != len(bindings.TypeArguments) {
		return mismatch()
	}
	copy(bindings.TypeArguments, call.SelectorTypes)
	// Gather only established types before contextualizing any bare literal.
	// Neither call order nor argument order gives an untyped sibling priority.
	for i, formal := range formals {
		arg := &call.Arguments[i]
		source := sources[i]
		if source != nil {
			if formal.Kind != TypeArray {
				return mismatch()
			}
			if computed[i] {
				key := parsedFunctionOriginNode(source, p.SourceFiles).Primary.Start
				local := owner.arrayLocal(key)
				if local == nil {
					return mismatch()
				}
				arg.Type = local.Type
				arg.Array = &ArrayOperand{Owner: owner.ID, Local: key}
			} else if lit, ok := source.(*ast.ArrayLiteral); !ok || lit.ArrayType != nil {
				id, init, d := b.buildSource(source, 0)
				if d != nil {
					return d
				}
				arg.Type = id
				arg.Array = &ArrayOperand{Owner: owner.ID, Init: init}
			}
		}
		if !arg.Type.Valid() {
			continue
		}
		actual, ok := p.Types.Find(arg.Type)
		if !ok {
			return mismatch()
		}
		if elem, pattern := p.Types.arrayBinder(formal, fn); pattern {
			if actual.Kind != TypeArray || actual.FixedLength != formal.FixedLength || actual.Length != formal.Length {
				return mismatch()
			}
			formal = elem
			actual, ok = p.Types.Find(actual.Element)
			if !ok {
				return mismatch()
			}
		}
		if formal.Kind == TypeGenericParameter && !p.bindTuplePattern(formal, actual, fn, &bindings) {
			return mismatch()
		}
	}
	for i, source := range sources {
		arg := &call.Arguments[i]
		if source == nil || arg.Type.Valid() {
			continue
		}
		formal := formals[i]
		target := formal.ID
		if elem, pattern := p.Types.arrayBinder(formal, fn); pattern {
			slot := slices.Index(fn.GenericParameters, elem.Name)
			if slot < 0 {
				return mismatch()
			}
			element := bindings.TypeArguments[slot]
			at := parsedFunctionOriginNode(source, p.SourceFiles)
			if !element.Valid() {
				// Infer once. A fixed formal supplies the outer length, never a
				// default for the elements or a conversion of a typed array.
				lit, ok := source.(*ast.ArrayLiteral)
				if !ok {
					return mismatch()
				}
				id, init, d := b.buildShape(lit, 0, formal)
				if d != nil {
					return d
				}
				arg.Type = id
				arg.Array = &ArrayOperand{Owner: owner.ID, Init: init}
				continue
			}
			target = add(Type{Kind: TypeArray, Element: element, FixedLength: formal.FixedLength, Length: formal.Length, Origin: at})
		}
		id, init, d := b.buildSource(source, target)
		if d != nil {
			return d
		}
		arg.Type = id
		arg.Array = &ArrayOperand{Owner: owner.ID, Init: init}
	}
	if _, ok := p.BindGenericCallArguments(*call, fn.ID); !ok {
		return mismatch()
	}
	return nil
}

// Substitute only a fully checked binder. Prefer an actual array identity
// when the generic returns its input shape; never expose the open signature.
func (p IndexedProgram) genericArrayResult(call CallExpr, fn Function, result CallCandidateResult) (TypeID, bool) {
	if !p.hasArrayBinder(fn) || len(result.GenericBindings) != 1 {
		return 0, false
	}
	bound := result.GenericBindings[0]
	if bound.Candidate != fn.ID || bound.Deferred {
		return 0, false
	}
	shape, _ := p.Types.Find(fn.Result)
	elem, ok := p.Types.arrayBinder(shape, fn)
	if !ok {
		return 0, false
	}
	slot := slices.Index(fn.GenericParameters, elem.Name)
	if slot < 0 || slot >= len(bound.TypeArguments) {
		return 0, false
	}
	shape.Element = bound.TypeArguments[slot]
	for _, arg := range call.Arguments {
		t, found := p.Types.Find(arg.Type)
		if found && t.Kind == TypeArray && t.Element == shape.Element && t.FixedLength == shape.FixedLength && t.Length == shape.Length {
			return t.ID, true
		}
	}
	id := p.Types.bodyShape(shape)
	return id, id.Valid()
}
func (p *IndexedProgram) callBodyAllocator() func(Type) TypeID {
	allocate := signatureTypeAllocator(p.Types)
	return func(t Type) TypeID {
		if id := p.Types.bodyShape(t); id.Valid() {
			return id
		}
		if t.Kind == TypeTuple {
			for _, old := range p.Types {
				if old.Kind == TypeTuple && !old.Declaration.Valid() && old.Application == nil && slices.Equal(old.Elements, t.Elements) && slices.Equal(old.ElementNames, t.ElementNames) && slices.Equal(old.ElementDefaults, t.ElementDefaults) {
					return old.ID
				}
			}
		}
		t.ID = allocate()
		p.Types = append(p.Types, t)
		return t.ID
	}
}
