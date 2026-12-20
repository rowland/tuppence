package ir

import (
	"fmt"
	"strings"

	"github.com/rowland/tuppence/tup/ast"
)

// ArrayInit is a single publication. Elements are evaluations in source order,
// not stores. A fixed fill evaluates its one source operand just once.
type ArrayInit struct {
	Origin    Origin
	Length    uint64 // Literal/fixed count; dynamic blocks use Generator.Capacity.
	Generator *ArrayGenerator
	Shift     *ArrayShift
	Fill      bool
	Elements  []ArrayElement
}

type ArrayElement struct {
	Computation []ArrayStep
	Origin      Origin
	Type        TypeID
	Literal     LiteralKind
	Text        string
	Constructor FunctionID
	Fields      []ArrayElement
	Nested      *ArrayInit
	Label       string
}

// Constructor selection depends on admissible storage, not the literal's
// spelling. A large scalar table should not rescan the overloads per cell.
type arrayLiteralKey struct {
	target     TypeID
	kind       LiteralKind
	applicable IntegerLiteralApplicability
	negated    bool
}
type arrayConstructors map[arrayLiteralKey]FunctionID

func (cache arrayConstructors) resolve(p *IndexedProgram, scope ScopeID, target TypeID, arg CallArgument, install bool) (FunctionID, bool) {
	key := arrayLiteralKey{target, arg.Literal, arg.LiteralApplicability, arg.LiteralNegated}
	if id, ok := cache[key]; ok {
		return id, true
	}
	if install {
		p.ensureStorageConstructor(target)
	}
	id, _, ok := p.literalConstructor(scope, target, arg)
	if !ok && arg.Literal == LiteralString && p.IntrinsicStorage(target) == StorageBytes {
		ok = true
	}
	if ok {
		cache[key] = id
	}
	return id, ok
}

func (p IndexedProgram) arrayPrefixMatches(scope ScopeID, prefix ast.ArrayLiteralType, target Type) bool {
	if prefix == nil {
		return true
	}
	var ref *ast.TypeReference
	switch v := prefix.(type) {
	case *ast.FixedSizeArrayType:
		size, ok := v.Size.(*ast.IntegerLiteral)
		if !ok || !target.FixedLength || size.IntegerValue < 0 || uint64(size.IntegerValue) != target.Length {
			return false
		}
		ref, _ = v.ElementType.(*ast.TypeReference)
	case *ast.TypeReference:
		ref = v
	}
	if ref == nil || len(ref.Identifiers) != 0 {
		return false
	}
	id, ok := p.ResolveTypeName(scope, ref.TypeIdentifier.Name)
	if !ok {
		return false
	}
	if _, fixed := prefix.(*ast.FixedSizeArrayType); fixed {
		return target.Element == id
	}
	if t, ok := p.Types.Find(id); ok && t.Kind == TypeArray && t.FixedLength {
		return target.FixedLength && t.Length == target.Length && target.Element == t.Element
	}
	return !target.FixedLength && id == target.Element
}

func (p *IndexedProgram) checkArrayReturn(c *pendingFunction, add func(Type) TypeID, declaredUnion bool) *Diagnostic {
	node, _, ok := statementFreeBodyExpression(c.parsed)
	expr, _ := node.(ast.Expression)
	fn := c.function
	if declaredUnion {
		fn.DeclaredArrayUnion = true
		for i := range p.Functions {
			if p.Functions[i].ID == fn.ID {
				p.Functions[i].DeclaredArrayUnion = true
				break
			}
		}
	}
	builder := arrayBuilder{owner: fn, p: p, scope: c.declaration.Scope, add: add, cache: arrayConstructors{}}
	computed := false
	if !ok && c.parsed.Body != nil && c.parsed.Body.Body != nil {
		body := c.parsed.Body.Body
		result := body.Expression
		if ret, explicit := result.(*ast.ReturnExpression); explicit {
			result = ret.Expression
		}
		var d *Diagnostic
		expr, d = builder.checkArrayBindings(body, result)
		if d != nil {
			return d
		}
		if expr != nil && parsedBareName(result) != "" {
			at := parsedFunctionOriginNode(expr, p.SourceFiles)
			owner, _ := p.Functions.Find(fn.ID)
			if owner.arrayLocal(at.Primary.Start) != nil {
				return p.returnBoundArray(fn, at)
			}
			computed = !templateArray(expr)
		}
	}
	lit, isArray := expr.(*ast.ArrayLiteral)
	if !isArray && !isGenerator(expr) {
		return nil
	}
	if !fn.ResultPending && !fn.DeclaredArrayUnion && !isGenerator(expr) {
		if t, ok := p.Types.Find(fn.Result); !ok || t.Kind != TypeArray {
			return nil
		}
	}
	target := fn.Result
	if computed && fn.ResultPending {
		var constrained bool
		target, constrained = p.arrayUseContext(c, lit)
		if constrained && !target.Valid() {
			return nil
		} // The call pass reports the ambiguity.
	}
	id, a, d := builder.buildArrayExit(expr, target)
	if d != nil {
		return d
	}
	for i := range p.Functions {
		if p.Functions[i].ID == fn.ID {
			if computed {
				p.bindArray(fn.ID, ArrayLocal{Type: id, Init: *a})
				p.Functions[i].ReturnedArray = a.Origin.Primary.Start
			} else {
				p.Functions[i].BodyArray = a
			}
			if fn.DeclaredArrayUnion {
				p.Functions[i].ArrayTail = id
			} else {
				p.Functions[i].Result = id
				p.Functions[i].ResultPending = false
			}
			break
		}
	}
	return nil
}

func (b arrayBuilder) buildSource(expr ast.Expression, target TypeID) (TypeID, *ArrayInit, *Diagnostic) {
	if isGenerator(expr) {
		return b.generator(expr, target)
	}
	return b.build(expr.(*ast.ArrayLiteral), target)
}

func (builder arrayBuilder) build(lit *ast.ArrayLiteral, id TypeID) (TypeID, *ArrayInit, *Diagnostic) {
	return builder.buildShape(lit, id, Type{})
}

// A generic formal can fix the outer shape without fixing the element.
func (builder arrayBuilder) buildShape(lit *ast.ArrayLiteral, id TypeID, shape Type) (TypeID, *ArrayInit, *Diagnostic) {
	p, scope := builder.p, builder.scope
	a := &ArrayInit{Origin: parsedFunctionOriginNode(lit, p.SourceFiles), Length: uint64(len(lit.Elements))}
	fail := func(code, msg string, at Origin) *Diagnostic {
		return &Diagnostic{Severity: SeverityError, Code: code, Message: msg, Origin: at}
	}

	if !id.Valid() {
		if lit.ArrayType == nil && len(lit.Elements) == 0 {
			return 0, nil, fail("ARRAY_ELEMENT_UNKNOWN", "empty array needs an element type", a.Origin)
		}
		id = builder.inferShape(lit, a, shape)
		if !id.Valid() {
			// Inference retains the successful prefix, so its length identifies
			// the failing element. Prefix/type lookup failures have no such list.
			if i := len(a.Elements); a.Elements != nil && i < len(lit.Elements) {
				at := parsedFunctionOriginNode(lit.Elements[i], p.SourceFiles)
				if !a.Origin.Primary.contains(at.Primary) {
					at = a.Origin
				}
				return 0, nil, fail("ARRAY_ELEMENT_UNKNOWN", fmt.Sprintf("cannot infer type of array element %d", i), at)
			}
			return 0, nil, fail("ARRAY_ELEMENT_UNKNOWN", "cannot infer array element type", a.Origin)
		}
	}
	target, ok := p.Types.Find(id)
	if !ok || target.Kind != TypeArray {
		return 0, nil, fail("ARRAY_TYPE_MISMATCH", "expected an array element", a.Origin)
	}
	if !p.arrayPrefixMatches(scope, lit.ArrayType, target) {
		return 0, nil, fail("ARRAY_TYPE_MISMATCH", "array literal does not match the result type", a.Origin)
	}
	if lit.Initializer != nil {
		return 0, nil, fail("ARRAY_INITIALIZER_UNSUPPORTED", "nested array initializer blocks are not checked yet", a.Origin)
	}
	if target.FixedLength && target.Length != a.Length {
		if a.Length != 1 || target.Length == 0 || lit.ArrayType == nil {
			return 0, nil, fail("ARRAY_LENGTH_MISMATCH", fmt.Sprintf("expected %d elements, got %d", target.Length, a.Length), a.Origin)
		}
		a.Fill = true
		a.Length = target.Length
	}
	if a.Elements == nil {
		a.Elements = make([]ArrayElement, 0, len(lit.Elements))
		element, _ := p.Types.Find(target.Element)
		for i, node := range lit.Elements {
			expected := target.Element
			if element.Kind == TypeUnion {
				if arg, _, scalar := arrayScalar(node); scalar {
					selected, ambiguous := builder.cache.unionTarget(p, scope, element, arg, true)
					at := parsedFunctionOriginNode(node, p.SourceFiles)
					if ambiguous {
						return 0, nil, fail("ARRAY_ELEMENT_AMBIGUOUS", fmt.Sprintf("array element %d fits several union members; specify its type explicitly", i), at)
					}
					if !selected.Valid() {
						return 0, nil, fail("ARRAY_ELEMENT_TYPE", fmt.Sprintf("array element %d fits no union member", i), at)
					}
					expected = selected
				}
			}
			// A typed row has its own length and element diagnostics. Do not
			// replace those with a generic error at the outer element.
			if row, ok := node.(*ast.ArrayLiteral); ok && element.Kind == TypeArray {
				id, init, d := builder.build(row, expected)
				if d != nil {
					return 0, nil, d
				}
				a.Elements = append(a.Elements, ArrayElement{Origin: init.Origin, Type: id, Nested: init})
				continue
			}
			e, ok := builder.element(node, expected, a.Origin)
			if !ok {
				return 0, nil, fail("ARRAY_ELEMENT_TYPE", fmt.Sprintf("cannot construct array element %d", i), e.Origin)
			}
			a.Elements = append(a.Elements, e)
		}
	}
	return id, a, nil
}

func (p IndexedProgram) validArrayReturn(fn Function, scope ScopeID) bool {
	a := fn.BodyArray
	t, ok := p.Types.Find(fn.arrayTailType())
	if !ok || t.Kind != TypeArray || fn.Generic || fn.BodyTuple != nil || fn.BodyReference.Valid() || fn.BodyCall.Valid() || fn.BodyConstructor.Valid() || !a.Origin.Valid() || !fn.Origin.Primary.contains(a.Origin.Primary) {
		return false
	}
	return p.validArraySource(fn, a, t, scope)
}

func (p IndexedProgram) validArraySource(fn Function, a *ArrayInit, t Type, scope ScopeID) bool {
	if t.Kind != TypeArray || !a.Origin.Valid() {
		return false
	}
	if a.Shift != nil {
		return p.validArrayShift(fn, a, t, scope)
	}
	if a.Generator != nil {
		return p.validGenerator(fn, a, t, scope)
	}
	return p.validArrayInit(fn, a, t, scope, arrayConstructors{})
}

func (p IndexedProgram) validArrayInit(fn Function, a *ArrayInit, t Type, scope ScopeID, cache arrayConstructors) bool {
	if a.Generator != nil || a.Shift != nil || t.Kind != TypeArray || !a.Origin.Valid() {
		return false
	}
	if t.FixedLength && a.Length != t.Length {
		return false
	}
	if a.Fill {
		if !t.FixedLength || len(a.Elements) != 1 || t.Length <= 1 {
			return false
		}
	} else if a.Length != uint64(len(a.Elements)) {
		return false
	}
	end := a.Origin.Primary.Start
	for _, e := range a.Elements {
		if e.Origin.Primary.Start < end || e.Origin.Primary.Start <= a.Origin.Primary.Start || e.Origin.Primary.End >= a.Origin.Primary.End {
			return false
		}
		end = e.Origin.Primary.End
		if e.Label != "" || !a.Origin.Primary.contains(e.Origin.Primary) {
			return false
		}
		if !p.arrayAccepts(t.Element, e.Type) {
			return false
		}
		if !p.validArrayElement(fn, e, t.Element, scope, cache) {
			return false
		}
	}
	return true
}

func (p IndexedProgram) validArrayElement(fn Function, e ArrayElement, target TypeID, scope ScopeID, cache arrayConstructors) bool {
	if !e.Origin.Valid() {
		return false
	}
	if e.Computation != nil {
		if e.Fields != nil || e.Nested != nil || e.Literal != 0 || e.Text != "" || e.Constructor.Valid() {
			return false
		}
		g := scalarChecker{arrayBuilder: arrayBuilder{p: &p, scope: scope, cache: cache}, fn: fn}
		return g.validate(e.Computation, e.Origin) == e.Type
	}
	if e.Nested != nil {
		t, ok := p.Types.Find(e.Type)
		return ok && e.Fields == nil && e.Literal == 0 && e.Text == "" && !e.Constructor.Valid() && e.Nested.Origin.Primary == e.Origin.Primary && p.validArrayInit(fn, e.Nested, t, scope, cache)
	}
	if e.Fields != nil {
		t, ok := p.Types.Find(e.Type)
		if !ok || t.Kind != TypeTuple || t.Declaration.Valid() || len(t.Elements) != len(e.Fields) || e.Literal != 0 || e.Text != "" || e.Constructor.Valid() {
			return false
		}
		end := e.Origin.Primary.Start
		for i, f := range e.Fields {
			label := ""
			if t.ElementNames != nil {
				if i >= len(t.ElementNames) {
					return false
				}
				label = t.ElementNames[i]
			}
			if f.Label != label || f.Type != t.Elements[i] || !e.Origin.Primary.contains(f.Origin.Primary) || f.Origin.Primary.Start < end || f.Origin.Primary.Start <= e.Origin.Primary.Start || f.Origin.Primary.End >= e.Origin.Primary.End || !p.validArrayElement(fn, f, f.Type, scope, cache) {
				return false
			}
			end = f.Origin.Primary.End
		}
		return true
	}
	arg := CallArgument{Literal: e.Literal, LiteralTemplate: true}
	switch e.Literal {
	case LiteralInteger:
		arg.LiteralNegated = strings.HasPrefix(e.Text, "-")
		sign, _, mag, ok := integerLiteralFacts(strings.TrimPrefix(e.Text, "-"))
		if !ok || sign != IntegerLiteralSignPositive {
			return false
		}
		arg.LiteralApplicability = IntegerLiteralApplicabilityForMagnitude(mag)
	case LiteralFloat:
		arg.LiteralNegated = strings.HasPrefix(e.Text, "-")
		if !isFloatLiteralSpelling(strings.TrimPrefix(e.Text, "-")) {
			return false
		}
	case LiteralBoolean:
		if e.Text == "true" {
			arg.BooleanValue = 1
		} else if e.Text != "false" {
			return false
		}
	case LiteralString:
		if _, ok := decodeStringLiteral(e.Text); !ok {
			return false
		}
	default:
		return false
	}
	if u, found := p.Types.Find(target); found && u.Kind == TypeUnion {
		selected, ambiguous := cache.unionTarget(&p, scope, u, arg, false)
		if ambiguous || selected != e.Type {
			return false
		}
	}
	ctor, ok := cache.resolve(&p, scope, e.Type, arg, false)
	if !ok || ctor != e.Constructor {
		return false
	}
	return true
}
