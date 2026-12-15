package ir

import (
	"fmt"

	"github.com/rowland/tuppence/tup/ast"
)

// ArrayInit is a single publication. Elements are evaluations in source order,
// not stores. A fixed fill evaluates its one source operand just once.
type ArrayInit struct {
	Origin   Origin
	Length   uint64
	Fill     bool
	Elements []ArrayElement
}

type ArrayElement struct {
	Origin      Origin
	Type        TypeID
	Literal     LiteralKind
	Text        string
	Constructor FunctionID
}

// Constructor selection depends on admissible storage, not the literal's
// spelling. A large scalar table should not rescan the overloads per cell.
type arrayLiteralKey struct {
	target     TypeID
	kind       LiteralKind
	applicable IntegerLiteralApplicability
}
type arrayConstructors map[arrayLiteralKey]FunctionID

func (cache arrayConstructors) resolve(p *IndexedProgram, scope ScopeID, target TypeID, arg CallArgument, install bool) (FunctionID, bool) {
	key := arrayLiteralKey{target, arg.Literal, arg.LiteralApplicability}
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

func (p *IndexedProgram) checkArrayReturn(c *pendingFunction) *Diagnostic {
	expr, _, ok := statementFreeBodyExpression(c.parsed)
	lit, isArray := expr.(*ast.ArrayLiteral)
	if !ok || !isArray {
		return nil
	}
	fn := c.function
	target, ok := p.Types.Find(fn.Result)
	if !ok || target.Kind != TypeArray {
		return nil
	}
	scope := c.declaration.Scope
	a := &ArrayInit{Origin: parsedFunctionOriginNode(lit, p.SourceFiles), Length: uint64(len(lit.Elements))}
	fail := func(code, msg string, at Origin) *Diagnostic {
		return &Diagnostic{Severity: SeverityError, Code: code, Message: msg, Origin: at}
	}
	if !p.arrayPrefixMatches(scope, lit.ArrayType, target) {
		return fail("ARRAY_TYPE_MISMATCH", "array literal does not match the result type", a.Origin)
	}
	if lit.Initializer != nil {
		return fail("ARRAY_INITIALIZER_UNSUPPORTED", "array initializer blocks are not checked yet", a.Origin)
	}
	if target.FixedLength && target.Length != a.Length {
		if a.Length != 1 || target.Length == 0 || lit.ArrayType == nil {
			return fail("ARRAY_LENGTH_MISMATCH", fmt.Sprintf("expected %d elements, got %d", target.Length, a.Length), a.Origin)
		}
		a.Fill = true
		a.Length = target.Length
	}
	cache := arrayConstructors{}
	a.Elements = make([]ArrayElement, 0, len(lit.Elements))
	for i, node := range lit.Elements {
		at := parsedFunctionOriginNode(node, p.SourceFiles)
		if !a.Origin.Primary.contains(at.Primary) {
			at = a.Origin
		}
		arg, text, ok := fieldDefaultLiteral(node)
		e := ArrayElement{Origin: at, Type: target.Element, Literal: arg.Literal, Text: text}
		if ok {
			e.Constructor, ok = cache.resolve(p, scope, e.Type, arg, true)
		}
		if !ok {
			return fail("ARRAY_ELEMENT_TYPE", fmt.Sprintf("cannot construct array element %d", i), at)
		}
		a.Elements = append(a.Elements, e)
	}
	for i := range p.Functions {
		if p.Functions[i].ID == fn.ID {
			p.Functions[i].BodyArray = a
			break
		}
	}
	return nil
}

func (p IndexedProgram) validArrayReturn(fn Function, scope ScopeID) bool {
	a := fn.BodyArray
	t, ok := p.Types.Find(fn.Result)
	if !ok || t.Kind != TypeArray || fn.Generic || fn.BodyTuple != nil || fn.BodyReference.Valid() || fn.BodyCall.Valid() || fn.BodyConstructor.Valid() || !a.Origin.Valid() || !fn.Origin.Primary.contains(a.Origin.Primary) {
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
	cache := arrayConstructors{}
	end := a.Origin.Primary.Start
	for _, e := range a.Elements {
		if e.Origin.Primary.Start < end {
			return false
		}
		end = e.Origin.Primary.End
		if e.Type != t.Element || !e.Origin.Valid() || !a.Origin.Primary.contains(e.Origin.Primary) {
			return false
		}
		arg := CallArgument{Literal: e.Literal, LiteralTemplate: true}
		switch e.Literal {
		case LiteralInteger:
			sign, _, mag, ok := integerLiteralFacts(e.Text)
			if !ok || sign != IntegerLiteralSignPositive {
				return false
			}
			arg.LiteralApplicability = IntegerLiteralApplicabilityForMagnitude(mag)
		case LiteralFloat:
			if !isFloatLiteralSpelling(e.Text) {
				return false
			}
		case LiteralString:
			if _, ok := decodeStringLiteral(e.Text); !ok {
				return false
			}
		default:
			return false
		}
		ctor, ok := cache.resolve(&p, scope, e.Type, arg, false)
		if !ok || ctor != e.Constructor {
			return false
		}
	}
	return true
}
