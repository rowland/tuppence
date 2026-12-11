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

func assertFlatNamedLiteralBodyLogicalOrder(t *testing.T, p IndexedProgram, fn Function) {
	t.Helper()
	if fn.BodyTuple == nil || len(fn.BodyTuple.Members) != 2 {
		t.Fatalf("body tuple = %#v", fn.BodyTuple)
	}
	if !slices.Equal(fn.BodyTuple.LogicalSlots, []uint32{1, 0}) {
		t.Fatalf("logical slots = %#v", fn.BodyTuple.LogicalSlots)
	}
	logicalLeft, logicalRight := fn.BodyTuple.Members[1], fn.BodyTuple.Members[0]
	leftExpr, leftOK := p.Expressions.Find(logicalLeft)
	rightExpr, rightOK := p.Expressions.Find(logicalRight)
	if !leftOK || !rightOK || !leftExpr.Literal.Valid() || leftExpr.LiteralText != "1" ||
		!rightExpr.Literal.Valid() || rightExpr.LiteralText != "2" {
		t.Fatalf("logical literals left=%#v right=%#v", leftExpr, rightExpr)
	}
}

func compareFlatNamedLiteralBodies(t *testing.T, pA IndexedProgram, fnA Function, pB IndexedProgram, fnB Function) {
	t.Helper()
	for logical := range 2 {
		sourceA := logical
		sourceB := logical
		if fnA.BodyTuple.LogicalSlots != nil {
			sourceA = int(fnA.BodyTuple.LogicalSlots[logical])
		}
		if fnB.BodyTuple.LogicalSlots != nil {
			sourceB = int(fnB.BodyTuple.LogicalSlots[logical])
		}
		a, _ := pA.Expressions.Find(fnA.BodyTuple.Members[sourceA])
		b, _ := pB.Expressions.Find(fnB.BodyTuple.Members[sourceB])
		if a.LiteralText != b.LiteralText || a.Literal != b.Literal || a.ResolvedType != b.ResolvedType {
			t.Fatalf("slot %d: a=%#v b=%#v", logical, a, b)
		}
	}
}

func TestIdentifierLabeledFlatNamedResultLiteralPermutedBodyLowers(t *testing.T) {
	const consumer = "Int = Word\n" +
		"use = fn() (left: Int, right: Int) { (right: 2, left: 1) }\n"
	p, report := buildSelectiveWithLiteralDefaults(t, "lib", "", consumer)
	fn, ok := functionByName(p, "use")
	if len(report.Diagnostics) != 0 || !ok || len(p.Expressions) != 2 || !p.Valid() {
		t.Fatalf("build failed: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
	assertFlatNamedLiteralBodyLogicalOrder(t, p, fn)
}

func TestIdentifierLabeledFlatNamedResultLiteralMatchesPositional(t *testing.T) {
	const importLine = "Int = Word\n"
	const sig = "(left: Int, right: Int) "
	positional, reportPos := buildSelectiveWithLiteralDefaults(t, "lib", "", importLine+
		"pos = fn() "+sig+"{ (1, 2) }\n")
	labeled, reportLab := buildSelectiveWithLiteralDefaults(t, "lib", "", importLine+
		"lab = fn() "+sig+"{ (right: 2, left: 1) }\n")
	pos, posOK := functionByName(positional, "pos")
	lab, labOK := functionByName(labeled, "lab")
	if len(reportPos.Diagnostics) != 0 || len(reportLab.Diagnostics) != 0 || !posOK || !labOK || !positional.Valid() || !labeled.Valid() {
		t.Fatalf("build failed")
	}
	compareFlatNamedLiteralBodies(t, positional, pos, labeled, lab)
}

func TestIdentifierLabeledFlatNamedResultLiteralBodyAcceptsReturn(t *testing.T) {
	const importLine = "Int = Word\n"
	for _, body := range []string{
		"{ (right: 2, left: 1) }",
		"{ return (right: 2, left: 1) }",
	} {
		t.Run(body, func(t *testing.T) {
			consumer := importLine + "use = fn() (left: Int, right: Int) " + body + "\n"
			p, report := buildSelectiveWithLiteralDefaults(t, "lib", "", consumer)
			fn, ok := functionByName(p, "use")
			if len(report.Diagnostics) != 0 || !ok || !p.Valid() {
				t.Fatalf("build failed: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
			}
			assertFlatNamedLiteralBodyLogicalOrder(t, p, fn)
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

func flatNamedBodyExprLogical(p IndexedProgram, body *TupleBody, logical int) (ReferenceExpr, bool) {
	if body == nil || logical < 0 || logical >= len(body.Members) {
		return ReferenceExpr{}, false
	}
	source := logical
	if body.LogicalSlots != nil {
		source = int(body.LogicalSlots[logical])
	}
	return p.Expressions.Find(body.Members[source])
}

func assertFlatNamedMixedLiteralImportBody(t *testing.T, p IndexedProgram, fn Function) {
	t.Helper()
	if fn.BodyTuple == nil || len(fn.BodyTuple.Members) != 2 {
		t.Fatalf("body tuple = %#v", fn.BodyTuple)
	}
	if !slices.Equal(fn.BodyTuple.LogicalSlots, []uint32{1, 0}) {
		t.Fatalf("logical slots = %#v", fn.BodyTuple.LogicalSlots)
	}
	left, leftOK := flatNamedBodyExprLogical(p, fn.BodyTuple, 0)
	right, rightOK := flatNamedBodyExprLogical(p, fn.BodyTuple, 1)
	if !leftOK || !left.Literal.Valid() || left.LiteralText != "1" {
		t.Fatalf("logical left = %#v ok=%v", left, leftOK)
	}
	rightDecl := declarationByName(p, "right")
	if !rightOK || right.Name != "right" || right.Declaration != rightDecl.ID {
		t.Fatalf("logical right = %#v ok=%v", right, rightOK)
	}
}

func compareFlatNamedMixedLiteralImportBodies(t *testing.T, pA IndexedProgram, fnA Function, pB IndexedProgram, fnB Function) {
	t.Helper()
	for logical := range 2 {
		a, aOK := flatNamedBodyExprLogical(pA, fnA.BodyTuple, logical)
		b, bOK := flatNamedBodyExprLogical(pB, fnB.BodyTuple, logical)
		if !aOK || !bOK {
			t.Fatalf("slot %d: aOK=%v bOK=%v", logical, aOK, bOK)
		}
		if a.Literal.Valid() != b.Literal.Valid() {
			t.Fatalf("slot %d literal kind: a=%#v b=%#v", logical, a, b)
		}
		if a.Literal.Valid() {
			if a.LiteralText != b.LiteralText || a.Literal != b.Literal {
				t.Fatalf("slot %d literal: a=%#v b=%#v", logical, a, b)
			}
		} else if a.Declaration != b.Declaration || a.Name != b.Name {
			t.Fatalf("slot %d ref: a=%#v b=%#v", logical, a, b)
		}
	}
}

func TestIdentifierLabeledFlatMixedLiteralImportBodyLowers(t *testing.T) {
	const library = "right: 2\n"
	const consumer = "Int = Word\n(right) = import(\"lib\")\n" +
		"use = fn() (left: Int, right: Int) { (right: right, left: 1) }\n"
	p, report := buildSelectiveWithLiteralDefaults(t, "lib", library, consumer)
	fn, ok := functionByName(p, "use")
	if len(report.Diagnostics) != 0 || !ok || len(p.Expressions) != 2 || !p.Valid() {
		t.Fatalf("build failed: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
	assertFlatNamedMixedLiteralImportBody(t, p, fn)
}

func TestIdentifierLabeledFlatMixedLiteralImportMatchesPositional(t *testing.T) {
	const library = "right: 2\n"
	const importLine = "Int = Word\n(right) = import(\"lib\")\n"
	const sig = "(left: Int, right: Int) "
	positional, reportPos := buildSelectiveWithLiteralDefaults(t, "lib", library, importLine+
		"pos = fn() "+sig+"{ (1, right) }\n")
	labeled, reportLab := buildSelectiveWithLiteralDefaults(t, "lib", library, importLine+
		"lab = fn() "+sig+"{ (right: right, left: 1) }\n")
	pos, posOK := functionByName(positional, "pos")
	lab, labOK := functionByName(labeled, "lab")
	if len(reportPos.Diagnostics) != 0 || len(reportLab.Diagnostics) != 0 || !posOK || !labOK || !positional.Valid() || !labeled.Valid() {
		t.Fatalf("build failed")
	}
	assertFlatNamedMixedLiteralImportBody(t, labeled, lab)
	compareFlatNamedMixedLiteralImportBodies(t, positional, pos, labeled, lab)
}

func TestIdentifierLabeledFlatMixedLiteralImportBodyAcceptsReturn(t *testing.T) {
	const library = "right: 2\n"
	const importLine = "Int = Word\n(right) = import(\"lib\")\n"
	for _, body := range []string{
		"{ (right: right, left: 1) }",
		"{ return (right: right, left: 1) }",
	} {
		t.Run(body, func(t *testing.T) {
			consumer := importLine + "use = fn() (left: Int, right: Int) " + body + "\n"
			p, report := buildSelectiveWithLiteralDefaults(t, "lib", library, consumer)
			fn, ok := functionByName(p, "use")
			if len(report.Diagnostics) != 0 || !ok || !p.Valid() {
				t.Fatalf("build failed: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
			}
			assertFlatNamedMixedLiteralImportBody(t, p, fn)
		})
	}
}

func TestParsedIdentifierLabeledFlatLiteralTupleBodyReference(t *testing.T) {
	const consumer = "Int = Word\nuse = fn() (left: Int, right: Int) { (right: 2, left: 1) }\n"
	src := source.NewSource([]byte(consumer), "main.tup")
	module, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	fn := module.TopLevelItems[1].(*ast.FunctionDeclaration)
	files := SourceFileTable{{ID: 1, Path: "main.tup", Module: ModuleFileName{ModuleName: "main"}}}
	owner := parsedFunctionOriginNode(fn, files)
	body, ok := parsedStructuredPositionalTupleBodyReference(fn, owner, files)
	if !ok || body.structured == nil || !body.structured.identifierLabels ||
		len(body.structured.members) != 2 || body.structured.members[0].literal == nil || body.structured.members[0].literal.text != "2" ||
		body.structured.members[1].literal == nil || body.structured.members[1].literal.text != "1" ||
		!slices.Equal(body.structured.memberLabels, []string{"right", "left"}) {
		t.Fatalf("parse = %v %#v", ok, body.structured)
	}
}

func TestParsedIdentifierLabeledFlatMixedLiteralImportTupleBodyReference(t *testing.T) {
	const consumer = "Int = Word\n(right) = import(\"lib\")\n" +
		"use = fn() (left: Int, right: Int) { (right: right, left: 1) }\n"
	src := source.NewSource([]byte(consumer), "main.tup")
	module, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	fn := module.TopLevelItems[2].(*ast.FunctionDeclaration)
	files := SourceFileTable{{ID: 2, Path: "main.tup", Module: ModuleFileName{ModuleName: "main"}}}
	owner := parsedFunctionOriginNode(fn, files)
	body, ok := parsedStructuredPositionalTupleBodyReference(fn, owner, files)
	if !ok || body.structured == nil || !body.structured.identifierLabels ||
		len(body.structured.members) != 2 || body.structured.members[0].ref == nil || body.structured.members[0].ref.name != "right" ||
		body.structured.members[1].literal == nil || body.structured.members[1].literal.text != "1" ||
		!slices.Equal(body.structured.memberLabels, []string{"right", "left"}) {
		t.Fatalf("parse = %v %#v", ok, body.structured)
	}
}
