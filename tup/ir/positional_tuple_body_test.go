package ir

import (
	"slices"
	"strings"
	"testing"
)

func TestPositionalImportBodyOnNamedResultSignature(t *testing.T) {
	const library = "left: 1\nright: 2\n"
	const consumer = "Int: type ()\n(left, right) = import(\"lib\")\n" +
		"use = fn() (left: Int, right: Int) { (left, right) }\n"
	p, report := buildSelectiveFunctions(t, "lib", library, consumer)
	fn, ok := functionByName(p, "use")
	result, found := p.Types.Find(fn.Result)
	if len(report.Diagnostics) != 0 || !ok || !found || result.ElementNames == nil ||
		!slices.Equal(result.ElementNames, []string{"left", "right"}) ||
		fn.BodyTuple == nil || len(fn.BodyTuple.Members) != 2 || len(p.Expressions) != 2 || !p.Valid() {
		t.Fatalf("positional body on named result was not lowered: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
	leftDecl := declarationByName(p, "left")
	rightDecl := declarationByName(p, "right")
	leftExpr, leftOK := p.Expressions.Find(fn.BodyTuple.Members[0])
	rightExpr, rightOK := p.Expressions.Find(fn.BodyTuple.Members[1])
	if !leftOK || !rightOK || leftExpr.Name != "left" || leftExpr.Declaration != leftDecl.ID ||
		rightExpr.Name != "right" || rightExpr.Declaration != rightDecl.ID {
		t.Fatalf("members = %#v %#v", leftExpr, rightExpr)
	}
}

func TestPositionalPermutedImportBodyOnNamedResultSignature(t *testing.T) {
	const library = "left: 1\nright: 2\n"
	const consumer = "Int: type ()\n(left, right) = import(\"lib\")\n" +
		"use = fn() (left: Int, right: Int) { (right, left) }\n"
	p, report := buildSelectiveFunctions(t, "lib", library, consumer)
	fn, ok := functionByName(p, "use")
	if len(report.Diagnostics) != 0 || !ok || fn.BodyTuple == nil || len(p.Expressions) != 2 || !p.Valid() {
		t.Fatalf("permuted positional body on named result was not lowered: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
	rightDecl := declarationByName(p, "right")
	leftDecl := declarationByName(p, "left")
	rightExpr, rightOK := p.Expressions.Find(fn.BodyTuple.Members[0])
	leftExpr, leftOK := p.Expressions.Find(fn.BodyTuple.Members[1])
	if !rightOK || !leftOK || rightExpr.Name != "right" || rightExpr.Declaration != rightDecl.ID ||
		leftExpr.Name != "left" || leftExpr.Declaration != leftDecl.ID {
		t.Fatalf("source order members = %#v %#v", rightExpr, leftExpr)
	}
}

func TestPositionalTupleBodyKeepsSourceOrder(t *testing.T) {
	const library = "left: 1\nright: 2\n"
	for _, body := range []string{"{ (right, left) }", "{ return (right, left) }"} {
		t.Run(body, func(t *testing.T) {
			consumer := "Int: type ()\n(left, right) = import(\"lib\")\nuse = fn() (Int, Int) " + body + "\n"
			p, report := buildSelectiveFunctions(t, "lib", library, consumer)
			fn, ok := functionByName(p, "use")
			if len(report.Diagnostics) != 0 || !ok || len(p.Expressions) != 2 || !p.Valid() {
				t.Fatalf("positional tuple body was not lowered: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
			}
			result, ok := p.Types.Find(fn.Result)
			if !ok || result.Kind != TypeTuple || result.ElementNames != nil || len(result.Elements) != 2 || result.Elements[0] != result.Elements[1] {
				t.Fatalf("result tuple = %#v", result)
			}
			if fn.BodyReference.Valid() || fn.BodyTuple == nil || len(fn.BodyTuple.Members) != 2 ||
				fn.BodyTuple.Members[0] != p.Expressions[0].ID || fn.BodyTuple.Members[1] != p.Expressions[1].ID {
				t.Fatalf("body tuple = %#v\n%s", fn.BodyTuple, p.Dump())
			}
			right := slices.IndexFunc(p.Declarations, func(decl Declaration) bool { return decl.Name == "right" && decl.IntegerLiteral != nil })
			left := slices.IndexFunc(p.Declarations, func(decl Declaration) bool { return decl.Name == "left" && decl.IntegerLiteral != nil })
			if right < 0 || left < 0 || p.Expressions[0].Declaration != p.Declarations[right].ID || p.Expressions[0].Name != "right" ||
				p.Expressions[1].Declaration != p.Declarations[left].ID || p.Expressions[1].Name != "left" {
				t.Fatalf("member order was not source order: %s", p.Dump())
			}
			main, _ := p.Modules.Find(p.PrimaryModule)
			rightStart := uint32(strings.LastIndex(consumer, "right"))
			leftStart := uint32(strings.LastIndex(consumer, "left"))
			if p.Expressions[0].Origin.Primary != (Span{File: main.Files[0], Start: rightStart, End: rightStart + 5}) ||
				p.Expressions[1].Origin.Primary != (Span{File: main.Files[0], Start: leftStart, End: leftStart + 4}) ||
				p.Expressions[0].Origin.Primary.Start >= p.Expressions[1].Origin.Primary.Start {
				t.Fatalf("member origins = %#v %#v", p.Expressions[0].Origin, p.Expressions[1].Origin)
			}
			scopeCount := 0
			for _, scope := range p.Scopes {
				if scope.Kind == ScopeFunction && scope.Function == fn.ID && len(scope.Entries) == 0 {
					scopeCount++
					if p.Expressions[0].Scope != scope.ID || p.Expressions[1].Scope != scope.ID {
						t.Fatalf("members left the function scope: %s", p.Dump())
					}
				}
			}
			if scopeCount != 1 {
				t.Fatalf("function body scopes = %d\n%s", scopeCount, p.Dump())
			}
		})
	}
}

func functionByName(p IndexedProgram, name string) (Function, bool) {
	for _, function := range p.Functions {
		decl, ok := p.Declarations.Find(function.Declaration)
		if ok && decl.Name == name {
			return function, true
		}
	}
	return Function{}, false
}

func TestEmptyPositionalTupleBody(t *testing.T) {
	p, report := buildSelectiveFunctions(t, "lib", "answer: 1\n", "use = fn() () { () }\n")
	fn, ok := functionByName(p, "use")
	result, found := p.Types.Find(fn.Result)
	if len(report.Diagnostics) != 0 || !ok || !found || !result.Valid() || result.Kind != TypeTuple || result.Elements == nil || len(result.Elements) != 0 ||
		fn.BodyReference.Valid() || fn.BodyTuple == nil || len(fn.BodyTuple.Members) != 0 || len(p.Expressions) != 0 || !p.Valid() {
		t.Fatalf("empty tuple body was not retained: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
}

func TestPositionalTupleBodyRejectsMismatchedShapes(t *testing.T) {
	const library = "left: 1\nright: 2\n"
	for _, body := range []string{
		"{ (left,) }",
		"{ (x: left, y: right) }",
		"{ (missing, left) }",
	} {
		t.Run(body, func(t *testing.T) {
			consumer := "Int: type ()\n(left, right) = import(\"lib\")\nuse = fn() (Int, Int) " + body + "\n"
			p, report := buildSelectiveFunctions(t, "lib", library, consumer)
			if slices.ContainsFunc(p.Functions, func(fn Function) bool { return fn.BodyTuple != nil || fn.BodyReference.Valid() }) || len(p.Expressions) != 0 {
				t.Fatalf("unsupported tuple body was lowered: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
			}
		})
	}
}
