package ir

import "github.com/rowland/tuppence/tup/ast"

// The default type of each source expression contributes to the element
// union only when neither a result context nor a prefix fixes the type.
type arrayBuilder struct {
	owner Function
	p     *IndexedProgram
	scope ScopeID
	add   func(Type) TypeID
	cache arrayConstructors
}

func (b arrayBuilder) infer(lit *ast.ArrayLiteral, a *ArrayInit) TypeID {
	return b.inferShape(lit, a, Type{})
}

func (b arrayBuilder) inferShape(lit *ast.ArrayLiteral, a *ArrayInit, shape Type) TypeID {
	t := Type{Kind: TypeArray, Origin: a.Origin, FixedLength: shape.FixedLength, Length: shape.Length}
	if lit.ArrayType != nil {
		var ref *ast.TypeReference
		switch prefix := lit.ArrayType.(type) {
		case *ast.FixedSizeArrayType:
			size, ok := prefix.Size.(*ast.IntegerLiteral)
			if !ok || size.IntegerValue < 0 {
				return 0
			}
			t.FixedLength = true
			t.Length = uint64(size.IntegerValue)
			ref, _ = prefix.ElementType.(*ast.TypeReference)
		case *ast.TypeReference:
			ref = prefix
		}
		if ref == nil || len(ref.Identifiers) != 0 {
			return 0
		}
		id, ok := b.p.ResolveTypeName(b.scope, ref.TypeIdentifier.Name)
		if !ok {
			return 0
		}
		if target, ok := b.p.Types.Find(id); ok && target.Kind == TypeArray && target.FixedLength && !t.FixedLength {
			return id
		}
		t.Element = id
	} else {
		seen := map[TypeID]bool{}
		var members []TypeID
		a.Elements = make([]ArrayElement, 0, len(lit.Elements))
		for _, node := range lit.Elements {
			e, ok := b.element(node, 0, a.Origin)
			if !ok {
				return 0
			}
			if !seen[e.Type] {
				members = append(members, e.Type)
				seen[e.Type] = true
			}
			a.Elements = append(a.Elements, e)
		}
		if len(members) == 0 {
			return 0
		}
		t.Element = members[0]
		if len(members) > 1 {
			t.Element = b.add(Type{Kind: TypeUnion, Elements: members, Origin: a.Origin})
		}
	}
	return b.add(t)
}

func (b arrayBuilder) element(node ast.Expression, target TypeID, owner Origin) (ArrayElement, bool) {
	e := ArrayElement{Type: target, Origin: parsedFunctionOriginNode(node, b.p.SourceFiles)}
	if !owner.Primary.contains(e.Origin.Primary) {
		e.Origin = owner
	}
	switch node.(type) {
	case *ast.Identifier, *ast.FunctionIdentifier, *ast.MulDivExpression, *ast.AddSubExpression:
		g := generatorChecker{arrayBuilder: b, fn: b.owner}
		e.Type = g.compile(node, e.Origin, &e.Computation)
		return e, e.Type.Valid() && (!target.Valid() || b.p.arrayAccepts(target, e.Type))
	}
	if nested, ok := node.(*ast.ArrayLiteral); ok {
		id, a, d := b.build(nested, target)
		if d != nil {
			e.Origin = d.Origin
			return e, false
		}
		e.Type, e.Nested = id, a
		return e, true
	}
	if tuple, ok := node.(*ast.TupleLiteral); ok && !target.Valid() {
		t := Type{Kind: TypeTuple, Origin: e.Origin, Elements: []TypeID{}}
		e.Fields = make([]ArrayElement, 0, len(tuple.Members))
		if tuple.Labeled {
			t.ElementNames = make([]string, len(tuple.Members))
		}
		for i, m := range tuple.Members {
			if m.NumericLabel != "" {
				return e, false
			}
			f, ok := b.element(m.Value, 0, e.Origin)
			if !ok {
				return e, false
			}
			if m.Label != nil {
				if !tuple.Labeled {
					return e, false
				}
				f.Label = m.Label.Name
				t.ElementNames[i] = f.Label
			}
			e.Fields = append(e.Fields, f)
			t.Elements = append(t.Elements, f.Type)
		}
		if !validTupleElementNames(t.ElementNames, len(t.Elements)) {
			return e, false
		}
		e.Type = b.add(t)
		return e, true
	}
	arg, text, ok := arrayScalar(node)
	if !ok {
		return e, false
	}
	e.Literal, e.Text = arg.Literal, text
	if !e.Type.Valid() {
		e.Type, ok = b.p.defaultArrayLiteralType(b.scope, arg)
		if !ok {
			return e, false
		}
	}
	e.Constructor, ok = b.cache.resolve(b.p, b.scope, e.Type, arg, true)
	return e, ok
}
func arrayScalar(node ast.Expression) (CallArgument, string, bool) {
	arg, text, ok := fieldDefaultLiteral(node)
	switch x := node.(type) {
	case *ast.BooleanLiteral:
		arg = CallArgument{Literal: LiteralBoolean, LiteralTemplate: true}
		text = x.Value
		ok = (text == "true" || text == "false") && x.BooleanValue == (text == "true")
		if x.BooleanValue {
			arg.BooleanValue = 1
		}
	case *ast.UnaryExpression:
		if x.Operator != ast.OpNegSign {
			return CallArgument{}, "", false
		}
		arg, text, ok = fieldDefaultLiteral(x.Expression)
		if arg.Literal != LiteralInteger && arg.Literal != LiteralFloat {
			return CallArgument{}, "", false
		}
		arg.LiteralNegated = true
		text = "-" + text
	}
	return arg, text, ok
}

func (p IndexedProgram) arrayAccepts(target, actual TypeID) bool {
	if target == actual {
		return true
	}
	t, ok := p.Types.Find(target)
	if !ok || t.Kind != TypeUnion {
		return false
	}
	for _, member := range t.Elements {
		if member == actual {
			return true
		}
	}
	return false
}

// Look up the default only to break a tie between applicable semantic types.
// Storage selection belongs to each member's ordinary constructor resolver.
func (cache arrayConstructors) unionTarget(p *IndexedProgram, scope ScopeID, u Type, arg CallArgument, install bool) (TypeID, bool) {
	var first TypeID
	for _, member := range u.Elements {
		if member == first {
			continue
		}
		if _, ok := cache.resolve(p, scope, member, arg, install); !ok {
			continue
		}
		if !first.Valid() {
			first = member
			continue
		}
		fallback, ok := p.defaultArrayLiteralType(scope, arg)
		if ok && fallback != u.ID && p.arrayAccepts(u.ID, fallback) {
			if _, ok := cache.resolve(p, scope, fallback, arg, install); ok {
				return fallback, false
			}
		}
		return 0, true
	}
	return first, false
}

// An integer is outside integer range only if neither signed nor unsigned
// storage can represent it. These are storage facts, not nominal type names.
func (p IndexedProgram) defaultArrayLiteralType(scope ScopeID, arg CallArgument) (TypeID, bool) {
	if arg.Literal == LiteralInteger {
		arg.LiteralOutOfIntegerRange = !arg.LiteralApplicability.Allows(arg.LiteralNegated, StorageI64) && !arg.LiteralApplicability.Allows(arg.LiteralNegated, StorageU64)
	}
	return p.defaultLiteralType(scope, arg)
}
