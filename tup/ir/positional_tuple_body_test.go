package ir

import (
	"slices"
	"strings"
	"testing"
)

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
		"{ (1: right, 0: left) }",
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
