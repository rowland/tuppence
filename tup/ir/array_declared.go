package ir

import (
	"slices"

	"github.com/rowland/tuppence/tup/ast"
)

// Typed exits must already be members. A union-valued call can only pass
// through if every possible result is admitted by the enclosing signature.
func (p IndexedProgram) acceptsArrayExit(fn Function, id TypeID) bool {
	if !fn.DeclaredArrayUnion {
		return p.sameArrayShape(fn.arrayTailType(), id)
	}
	target, ok := p.Types.Find(fn.Result)
	if !ok {
		return false
	}
	actual := []TypeID{id}
	if p.isArrayUnion(id) {
		source, _ := p.Types.Find(id)
		actual = source.Elements
	}
	for _, x := range actual {
		if !slices.ContainsFunc(target.Elements, func(y TypeID) bool { return p.sameArrayShape(x, y) }) {
			return false
		}
	}
	return true
}

// Test a whole construction per distinct shape. Probe caches, generated
// constructors and anonymous types must not survive a losing alternative.
func (b arrayBuilder) buildArrayExit(expr ast.Expression, target TypeID) (TypeID, *ArrayInit, *Diagnostic) {
	if !b.p.isArrayUnion(target) {
		return b.buildSource(expr, target)
	}
	union, _ := b.p.Types.Find(target)
	var viable []TypeID
	probe := func() arrayBuilder {
		p := b.p.arrayProbe()
		p.Types = slices.Clip(p.Types)
		return arrayBuilder{owner: b.owner, p: &p, scope: b.scope, add: p.callBodyAllocator(), cache: arrayConstructors{}}
	}
	for _, id := range union.Elements {
		if slices.ContainsFunc(viable, func(other TypeID) bool { return b.p.sameArrayShape(id, other) }) {
			continue
		}
		if _, _, d := probe().buildSource(expr, id); d == nil {
			viable = append(viable, id)
		}
	}
	at := parsedFunctionOriginNode(expr, b.p.SourceFiles)
	if len(viable) == 0 {
		d := parsedCallDiagnostic(at, "ARRAY_TYPE_MISMATCH", "no declared array alternative accepts the whole initializer")
		return 0, nil, &d
	}
	if len(viable) == 1 {
		return b.buildSource(expr, viable[0])
	}
	// A lexical default can distinguish elements of the same shape, not a
	// choice between fixed and dynamic storage or two different lengths.
	trial := probe()
	id, _, d := trial.buildSource(expr, 0)
	if d == nil {
		inferred, _ := trial.p.Types.Find(id)
		first, _ := b.p.Types.Find(viable[0])
		var preferred TypeID
		for _, member := range viable {
			t, _ := b.p.Types.Find(member)
			if t.FixedLength != first.FixedLength || t.Length != first.Length {
				preferred = 0
				break
			}
			if t.Element == inferred.Element {
				preferred = member
			}
		}
		if preferred.Valid() {
			return b.buildSource(expr, preferred)
		}
	}
	diag := parsedCallDiagnostic(at, "ARRAY_RESULT_AMBIGUOUS", "multiple declared array alternatives apply; specify the array type")
	return 0, nil, &diag
}

func (p *IndexedProgram) checkDeclaredArrayTail(index int, tail ast.Expression) {
	fn := &p.Functions[index]
	if fn.ArrayTail.Valid() {
		return
	}
	name := parsedBareName(tail)
	if i := namedParameterIndex(fn.Parameters, name); i >= 0 && name != "" && p.acceptsArrayExit(*fn, fn.Parameters[i].Type) {
		fn.ArrayTailParameter = name
		fn.ArrayTail = fn.Parameters[i].Type
		return
	}
	if _, call := tail.(*ast.FunctionCall); call {
		return
	}
	at := fn.Origin
	if tail != nil {
		at = parsedFunctionOriginNode(tail, p.SourceFiles)
	}
	p.Diagnostics = append(p.Diagnostics, parsedCallDiagnostic(at, "ARRAY_TYPE_MISMATCH", "final expression is outside the declared array union"))
}
