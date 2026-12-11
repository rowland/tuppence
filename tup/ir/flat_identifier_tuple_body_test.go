package ir

import (
	"slices"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

func assertFlatNamedImportBodyLogicalOrder(t *testing.T, p IndexedProgram, fn Function) {
	t.Helper()
	if fn.BodyTuple == nil || len(fn.BodyTuple.Members) != 2 {
		t.Fatalf("body tuple = %#v", fn.BodyTuple)
	}
	if !slices.Equal(fn.BodyTuple.LogicalSlots, []uint32{1, 0}) {
		t.Fatalf("logical slots = %#v", fn.BodyTuple.LogicalSlots)
	}
	decls, names := bodyTupleMemberTargetsLogical(p, fn.BodyTuple)
	leftDecl := declarationByName(p, "left")
	rightDecl := declarationByName(p, "right")
	if len(decls) != 2 || names[0] != "left" || names[1] != "right" ||
		decls[0] != leftDecl.ID || decls[1] != rightDecl.ID {
		t.Fatalf("logical targets decls=%#v names=%q", decls, names)
	}
}

func TestIdentifierLabeledFlatNamedResultPermutedBodyLowers(t *testing.T) {
	const library = "left: 1\nright: 2\n"
	const consumer = "Int: type ()\n(left, right) = import(\"lib\")\n" +
		"use = fn() (left: Int, right: Int) { (right: right, left: left) }\n"
	p, report := buildSelectiveFunctions(t, "lib", library, consumer)
	fn, ok := functionByName(p, "use")
	if len(report.Diagnostics) != 0 || !ok || len(p.Expressions) != 2 || !p.Valid() {
		t.Fatalf("build failed: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
	assertFlatNamedImportBodyLogicalOrder(t, p, fn)
}

func TestIdentifierLabeledFlatNamedResultMatchesPositional(t *testing.T) {
	const library = "left: 1\nright: 2\n"
	const importLine = "Int: type ()\n(left, right) = import(\"lib\")\n"
	const sig = "(left: Int, right: Int) "
	positional, reportPos := buildSelectiveFunctions(t, "lib", library, importLine+
		"pos = fn() "+sig+"{ (left, right) }\n")
	labeled, reportLab := buildSelectiveFunctions(t, "lib", library, importLine+
		"lab = fn() "+sig+"{ (right: right, left: left) }\n")
	pos, posOK := functionByName(positional, "pos")
	lab, labOK := functionByName(labeled, "lab")
	if len(reportPos.Diagnostics) != 0 || len(reportLab.Diagnostics) != 0 || !posOK || !labOK || !positional.Valid() || !labeled.Valid() {
		t.Fatalf("build failed")
	}
	posDecls, posNames := bodyTupleMemberTargetsLogical(positional, pos.BodyTuple)
	labDecls, labNames := bodyTupleMemberTargetsLogical(labeled, lab.BodyTuple)
	for i := range posDecls {
		if posDecls[i] != labDecls[i] || posNames[i] != labNames[i] {
			t.Fatalf("slot %d: pos=%v %q lab=%v %q", i, posDecls[i], posNames[i], labDecls[i], labNames[i])
		}
	}
}

func TestIdentifierLabeledFlatNamedResultBodyAcceptsReturn(t *testing.T) {
	const library = "left: 1\nright: 2\n"
	const importLine = "Int: type ()\n(left, right) = import(\"lib\")\n"
	for _, body := range []string{
		"{ (right: right, left: left) }",
		"{ return (right: right, left: left) }",
	} {
		t.Run(body, func(t *testing.T) {
			consumer := importLine + "use = fn() (left: Int, right: Int) " + body + "\n"
			p, report := buildSelectiveFunctions(t, "lib", library, consumer)
			fn, ok := functionByName(p, "use")
			if len(report.Diagnostics) != 0 || !ok || !p.Valid() {
				t.Fatalf("build failed: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
			}
			assertFlatNamedImportBodyLogicalOrder(t, p, fn)
		})
	}
}

func TestIdentifierLabeledFlatPositionalResultIsNotLowered(t *testing.T) {
	const library = "left: 1\nright: 2\n"
	for _, body := range []string{
		"{ (left: left, right: right) }",
		"{ (x: left, y: right) }",
	} {
		t.Run(body, func(t *testing.T) {
			consumer := "Int: type ()\n(left, right) = import(\"lib\")\nuse = fn() (Int, Int) " + body + "\n"
			p, report := buildSelectiveFunctions(t, "lib", library, consumer)
			fn, ok := functionByName(p, "use")
			if !ok || fn.BodyTuple != nil || fn.BodyReference.Valid() || len(p.Expressions) != 0 {
				t.Fatalf("identifier flat body was lowered: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
			}
		})
	}
}

func TestParsedIdentifierLabeledFlatTupleBodyReference(t *testing.T) {
	const consumer = "Int: type ()\n(left, right) = import(\"lib\")\n" +
		"use = fn() (left: Int, right: Int) { (right: right, left: left) }\n"
	src := source.NewSource([]byte(consumer), "main.tup")
	module, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	fn := module.TopLevelItems[2].(*ast.FunctionDeclaration)
	files := SourceFileTable{{ID: 2, Path: "main.tup", Module: ModuleFileName{ModuleName: "main"}}}
	owner := parsedFunctionOriginNode(fn, files)
	body, ok := parsedStructuredPositionalTupleBodyReference(fn, owner, files)
	if !ok || body.structured == nil || !body.structured.identifierLabels || body.structured.numericLabels ||
		len(body.structured.members) != 2 || body.structured.members[0].ref == nil || body.structured.members[1].ref == nil ||
		!slices.Equal(body.structured.memberLabels, []string{"right", "left"}) {
		t.Fatalf("parse = %v %#v", ok, body.structured)
	}
}
