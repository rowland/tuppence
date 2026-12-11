package ir

import (
	"slices"
	"strings"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

func TestNumericTupleBodyKeepsSourceOrder(t *testing.T) {
	const library = "left: 1\nright: 2\n"
	for _, body := range []string{"{ (1: right, 0: left) }", "{ return (1: right, 0: left) }"} {
		t.Run(body, func(t *testing.T) {
			consumer := "Int: type ()\n(left, right) = import(\"lib\")\nuse = fn() (Int, Int) " + body + "\n"
			p, report := buildSelectiveFunctions(t, "lib", library, consumer)
			fn, ok := functionByName(p, "use")
			if len(report.Diagnostics) != 0 || !ok || fn.BodyTuple == nil || len(p.Expressions) != 2 || !p.Valid() {
				t.Fatalf("numeric tuple body was not lowered: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
			}
			result, found := p.Types.Find(fn.Result)
			if !found || result.Kind != TypeTuple || len(result.Elements) != 2 || result.Elements[0] != result.Elements[1] {
				t.Fatalf("result tuple = %#v", result)
			}
			if fn.BodyReference.Valid() || !slices.Equal(fn.BodyTuple.LogicalSlots, []uint32{1, 0}) ||
				fn.BodyTuple.Members[0] != p.Expressions[0].ID || fn.BodyTuple.Members[1] != p.Expressions[1].ID {
				t.Fatalf("body tuple = %#v\n%s", fn.BodyTuple, p.Dump())
			}
			right := slices.IndexFunc(p.Declarations, func(decl Declaration) bool { return decl.Name == "right" && decl.IntegerLiteral != nil })
			left := slices.IndexFunc(p.Declarations, func(decl Declaration) bool { return decl.Name == "left" && decl.IntegerLiteral != nil })
			if right < 0 || left < 0 || p.Expressions[0].Name != "right" || p.Expressions[0].Declaration != p.Declarations[right].ID ||
				p.Expressions[1].Name != "left" || p.Expressions[1].Declaration != p.Declarations[left].ID {
				t.Fatalf("source order was not preserved: %s", p.Dump())
			}
			main, _ := p.Modules.Find(p.PrimaryModule)
			rightStart := uint32(strings.LastIndex(consumer, "right"))
			leftStart := uint32(strings.LastIndex(consumer, "left"))
			if p.Expressions[0].Origin.Primary != (Span{File: main.Files[0], Start: rightStart, End: rightStart + 5}) ||
				p.Expressions[1].Origin.Primary != (Span{File: main.Files[0], Start: leftStart, End: leftStart + 4}) {
				t.Fatalf("member origins = %#v %#v", p.Expressions[0].Origin, p.Expressions[1].Origin)
			}
		})
	}
}

func TestUnpublishedNumericTupleBodyKeepsDiagnostic(t *testing.T) {
	const library = "left: 1\nright: 2\n"
	const consumer = "Int: type ()\n(left, right) = import(\"lib\")\nuse = fn() (Int, Int) { (1: missing, 0: left) }\n"
	p, report := buildNumericTupleBody(t, "lib", library, consumer)
	fn, ok := functionByName(p, "use")
	numeric := 0
	for _, diagnostic := range report.Diagnostics {
		if diagnostic.Code == "NUMERIC_TUPLE_UNSUPPORTED" {
			numeric++
		}
	}
	if !ok || fn.BodyTuple != nil || fn.BodyReference.Valid() || len(p.Expressions) != 0 || numeric != 1 || !p.Valid() {
		t.Fatalf("unpublished numeric body: function=%v diagnostics=%+v\n%s", ok, report.Diagnostics, p.Dump())
	}
}

func TestTupleBodiesShareSlotOrderType(t *testing.T) {
	const library = "left: 1\nright: \"x\"\n"
	const consumer = "Int: type ()\nString: type ()\n(left, right) = import(\"lib\")\n" +
		"pos = fn() (Int, String) { (left, right) }\n" +
		"num = fn() (Int, String) { (1: right, 0: left) }\n"
	p, report := buildSelectiveFunctions(t, "lib", library, consumer)
	pos, posOK := functionByName(p, "pos")
	num, numOK := functionByName(p, "num")
	result, found := p.Types.Find(pos.Result)
	intType, intOK := aliasTargetByName(p, "Int")
	stringType, stringOK := aliasTargetByName(p, "String")
	if len(report.Diagnostics) != 0 || !posOK || !numOK || !found || pos.Result != num.Result || !intOK || !stringOK ||
		result.Kind != TypeTuple || result.ElementNames != nil || !slices.Equal(result.Elements, []TypeID{intType, stringType}) ||
		pos.BodyTuple == nil || pos.BodyTuple.LogicalSlots != nil || num.BodyTuple == nil || !slices.Equal(num.BodyTuple.LogicalSlots, []uint32{1, 0}) ||
		!slices.Equal(pos.BodyTuple.Members, []ExprID{p.Expressions[0].ID, p.Expressions[1].ID}) ||
		!slices.Equal(num.BodyTuple.Members, []ExprID{p.Expressions[2].ID, p.Expressions[3].ID}) ||
		p.Expressions[0].Name != "left" || p.Expressions[1].Name != "right" ||
		p.Expressions[2].Name != "right" || p.Expressions[3].Name != "left" || !p.Valid() {
		t.Fatalf("tuple spellings did not share slot order: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
}

func aliasTargetByName(p IndexedProgram, name string) (TypeID, bool) {
	for _, alias := range p.Aliases {
		decl, ok := p.Declarations.Find(alias.Declaration)
		if ok && decl.Name == name {
			return alias.Target, true
		}
	}
	return 0, false
}

func TestTupleMemberFitsIntegerTupleExport(t *testing.T) {
	const intType = TypeID(2)
	const innerTuple = TypeID(0x73000001)
	pairTuple := &IntegerTupleTemplate{
		Origin:       testOrigin(),
		LogicalSlots: []uint32{0, 1},
		SourceMembers: []IntegerTupleMemberTemplate{
			{Slot: 0, Literal: IntegerLiteralTemplate{Text: "10", Sign: IntegerLiteralSignPositive, Base: 10, Magnitude: []byte{10}}},
			{Slot: 1, Literal: IntegerLiteralTemplate{Text: "20", Sign: IntegerLiteralSignPositive, Base: 10, Magnitude: []byte{20}}},
		},
	}
	p := IndexedProgram{
		Modules:     ModuleTable{{ID: 1, Name: "main", Files: []FileID{1}, Origin: testOrigin()}},
		SourceFiles: SourceFileTable{{ID: 1, Path: "main.tup", Module: ModuleFileName{ModuleName: "main"}}},
		Scopes: ScopeTable{
			{ID: 1, Module: 1, Kind: ScopeModule, Initial: true, Origin: testOrigin(), Entries: []ScopeEntry{{Name: "Int", Declaration: 2}}},
			{ID: 2, Module: 1, Kind: ScopeFunction, Parent: 1, Origin: testOrigin()},
		},
		Declarations: DeclarationTable{
			{ID: 2, Scope: 1, Name: "Int", Kind: DeclType, Exported: true, Origin: testOrigin()},
			{ID: 4, Scope: 1, Name: "pair", Kind: DeclValue, Exported: true, Origin: testOrigin(), IntegerTuple: pairTuple},
		},
		Types: TypeTable{
			{ID: intType, Declaration: 2, Name: "Int", Kind: TypeNominal, HomeModule: 1, Origin: testOrigin()},
			{ID: innerTuple, Kind: TypeTuple, Elements: []TypeID{intType, intType}, Origin: testOrigin()},
		},
		Aliases: TypeAliasTable{{Declaration: 2, Target: intType, Origin: testOrigin()}},
	}
	exportType, ok := p.integerTupleExportTypeID(2, pairTuple)
	if !ok || exportType != innerTuple {
		t.Fatalf("export anonymous type = %v ok=%v want %v", exportType, ok, innerTuple)
	}
	if !p.tupleMemberFitsSlot(2, 4, innerTuple) {
		t.Fatal("integer tuple export should fit a matching anonymous tuple slot")
	}
	if p.tupleMemberFitsSlot(2, 4, intType) {
		t.Fatal("integer tuple export must not fit a scalar slot")
	}
}

func TestIntegerTupleExportPublishesNestedTupleSlot(t *testing.T) {
	const library = "pair: (1: 20, 0: 10)\nleft: 1\n"
	consumer := "Int: type ()\n(pair, left) = import(\"lib\")\nuse = fn() ((Int, Int), Int) { (pair, left) }\n"
	p, report := buildSelectiveFunctions(t, "lib", library, consumer)
	fn, ok := functionByName(p, "use")
	result, found := p.Types.Find(fn.Result)
	intType, intOK := aliasTargetByName(p, "Int")
	if len(report.Diagnostics) != 0 || !ok || !found || !intOK || fn.BodyTuple == nil || len(p.Expressions) != 2 || !p.Valid() {
		t.Fatalf("nested tuple slot body was not published: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
	if result.Kind != TypeTuple || len(result.Elements) != 2 {
		t.Fatalf("result = %#v", result)
	}
	nested, nestedOK := p.Types.Find(result.Elements[0])
	if !nestedOK || nested.Kind != TypeTuple || !slices.Equal(nested.Elements, []TypeID{intType, intType}) || result.Elements[1] != intType {
		t.Fatalf("nested slot type = %#v", nested)
	}
	if len(fn.BodyTuple.Members) != 2 || fn.BodyTuple.LogicalSlots != nil {
		t.Fatalf("body tuple = %#v", fn.BodyTuple)
	}
}

func TestIntegerTupleExportRejectsScalarSlots(t *testing.T) {
	const library = "pair: (1: 20, 0: 10)\nleft: 1\n"
	consumer := "Int: type ()\n(pair, left) = import(\"lib\")\nuse = fn() (Int, Int) { (pair, left) }\n"
	p, report := buildSelectiveFunctions(t, "lib", library, consumer)
	fn, ok := functionByName(p, "use")
	if !ok || fn.BodyTuple != nil || fn.BodyReference.Valid() || !p.Valid() {
		t.Fatalf("scalar slot accepted integer tuple export: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
}

func TestIntegerTupleExportMemberPublishesNoBody(t *testing.T) {
	const library = "pair: (1: 20, 0: 10)\nleft: 1\n"
	for _, body := range []string{"{ (pair, left) }", "{ (1: left, 0: pair) }"} {
		t.Run(body, func(t *testing.T) {
			consumer := "Int: type ()\nString: type ()\n(pair, left) = import(\"lib\")\nuse = fn() (String, Int) " + body + "\n"
			p, report := buildSelectiveFunctions(t, "lib", library, consumer)
			fn, ok := functionByName(p, "use")
			if !ok || fn.BodyTuple != nil || fn.BodyReference.Valid() || !p.Valid() {
				t.Fatalf("integer tuple export body was published: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
			}
		})
	}
}

func TestSwappedTupleSlotTypesPublishNoBody(t *testing.T) {
	const library = "left: 1\nright: \"x\"\n"
	for _, body := range []string{"{ (left, right) }", "{ (1: right, 0: left) }"} {
		t.Run(body, func(t *testing.T) {
			consumer := "Int: type ()\nString: type ()\n(left, right) = import(\"lib\")\nuse = fn() (String, Int) " + body + "\n"
			p, report := buildSelectiveFunctions(t, "lib", library, consumer)
			fn, ok := functionByName(p, "use")
			if !ok || fn.BodyTuple != nil || fn.BodyReference.Valid() || !p.Valid() {
				t.Fatalf("swapped tuple body was published: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
			}
		})
	}
}

func assertNumericFlatNamedImportBodyLogicalOrder(t *testing.T, p IndexedProgram, fn Function) {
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

func TestNumericFlatNamedResultPermutedBodyLowers(t *testing.T) {
	const library = "left: 1\nright: 2\n"
	const consumer = "Int: type ()\n(left, right) = import(\"lib\")\n" +
		"use = fn() (left: Int, right: Int) { (1: right, 0: left) }\n"
	p, report := buildSelectiveFunctions(t, "lib", library, consumer)
	fn, ok := functionByName(p, "use")
	if len(report.Diagnostics) != 0 || !ok || len(p.Expressions) != 2 || !p.Valid() {
		t.Fatalf("build failed: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
	assertNumericFlatNamedImportBodyLogicalOrder(t, p, fn)
}

func TestNumericFlatNamedResultMatchesPositionalNamedSignature(t *testing.T) {
	const library = "left: 1\nright: 2\n"
	const importLine = "Int: type ()\n(left, right) = import(\"lib\")\n"
	const sig = "(left: Int, right: Int) "
	consumer := importLine +
		"pos = fn() " + sig + "{ (left, right) }\n" +
		"num = fn() " + sig + "{ (1: right, 0: left) }\n"
	p, report := buildSelectiveFunctions(t, "lib", library, consumer)
	pos, posOK := functionByName(p, "pos")
	num, numOK := functionByName(p, "num")
	if len(report.Diagnostics) != 0 || !posOK || !numOK || !p.Valid() {
		t.Fatalf("build failed: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
	posDecls, posNames := bodyTupleMemberTargetsLogical(p, pos.BodyTuple)
	numDecls, numNames := bodyTupleMemberTargetsLogical(p, num.BodyTuple)
	for i := range posDecls {
		if posDecls[i] != numDecls[i] || posNames[i] != numNames[i] {
			t.Fatalf("slot %d: pos=%v %q num=%v %q", i, posDecls[i], posNames[i], numDecls[i], numNames[i])
		}
	}
	if pos.BodyTuple.LogicalSlots != nil || !slices.Equal(num.BodyTuple.LogicalSlots, []uint32{1, 0}) {
		t.Fatalf("positional logical=%v numeric logical=%v", pos.BodyTuple.LogicalSlots, num.BodyTuple.LogicalSlots)
	}
}

func TestNumericFlatNamedResultBodyAcceptsReturn(t *testing.T) {
	const library = "left: 1\nright: 2\n"
	const importLine = "Int: type ()\n(left, right) = import(\"lib\")\n"
	for _, body := range []string{
		"{ (1: right, 0: left) }",
		"{ return (1: right, 0: left) }",
	} {
		t.Run(body, func(t *testing.T) {
			consumer := importLine + "use = fn() (left: Int, right: Int) " + body + "\n"
			p, report := buildSelectiveFunctions(t, "lib", library, consumer)
			fn, ok := functionByName(p, "use")
			if len(report.Diagnostics) != 0 || !ok || !p.Valid() {
				t.Fatalf("build failed: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
			}
			assertNumericFlatNamedImportBodyLogicalOrder(t, p, fn)
		})
	}
}

func TestParsedNumericFlatNamedTupleBodyReference(t *testing.T) {
	const consumer = "Int: type ()\n(left, right) = import(\"lib\")\n" +
		"use = fn() (left: Int, right: Int) { (1: right, 0: left) }\n"
	src := source.NewSource([]byte(consumer), "main.tup")
	module, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	fn := module.TopLevelItems[2].(*ast.FunctionDeclaration)
	files := SourceFileTable{{ID: 2, Path: "main.tup", Module: ModuleFileName{ModuleName: "main"}}}
	owner := parsedFunctionOriginNode(fn, files)
	body, ok := parsedNumericTupleBodyReference(fn, owner, files)
	if !ok || body.structured != nil || len(body.members) != 2 ||
		!slices.Equal(body.logicalSlots, []uint32{1, 0}) || body.members[0].name != "right" || body.members[1].name != "left" {
		t.Fatalf("parse = %v %#v", ok, body)
	}
	if body.unsupported.Code != "NUMERIC_TUPLE_UNSUPPORTED" {
		t.Fatalf("unsupported = %#v", body.unsupported)
	}
}

func TestNumericFlatNamedResultLiteralPermutedBodyLowers(t *testing.T) {
	const consumer = "Int = Word\n" +
		"use = fn() (left: Int, right: Int) { (1: 2, 0: 1) }\n"
	p, report := buildSelectiveWithLiteralDefaults(t, "lib", "", consumer)
	fn, ok := functionByName(p, "use")
	if len(report.Diagnostics) != 0 || !ok || len(p.Expressions) != 2 || !p.Valid() {
		t.Fatalf("build failed: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
	assertFlatNamedLiteralBodyLogicalOrder(t, p, fn)
}

func TestNumericFlatNamedResultLiteralMatchesPositional(t *testing.T) {
	const importLine = "Int = Word\n"
	const sig = "(left: Int, right: Int) "
	consumer := importLine +
		"pos = fn() " + sig + "{ (1, 2) }\n" +
		"num = fn() " + sig + "{ (1: 2, 0: 1) }\n"
	p, report := buildSelectiveWithLiteralDefaults(t, "lib", "", consumer)
	pos, posOK := functionByName(p, "pos")
	num, numOK := functionByName(p, "num")
	if len(report.Diagnostics) != 0 || !posOK || !numOK || !p.Valid() {
		t.Fatalf("build failed: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
	compareFlatNamedLiteralBodies(t, p, pos, p, num)
}

func TestNumericFlatNamedResultLiteralBodyAcceptsReturn(t *testing.T) {
	const importLine = "Int = Word\n"
	for _, body := range []string{
		"{ (1: 2, 0: 1) }",
		"{ return (1: 2, 0: 1) }",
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

func TestParsedNumericFlatNamedLiteralTupleBodyReference(t *testing.T) {
	const consumer = "Int = Word\n" +
		"use = fn() (left: Int, right: Int) { (1: 2, 0: 1) }\n"
	src := source.NewSource([]byte(consumer), "main.tup")
	module, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	fn := module.TopLevelItems[1].(*ast.FunctionDeclaration)
	files := SourceFileTable{{ID: 2, Path: "main.tup", Module: ModuleFileName{ModuleName: "main"}}}
	owner := parsedFunctionOriginNode(fn, files)
	body, ok := parsedStructuredPositionalTupleBodyReference(fn, owner, files)
	if !ok || body.structured == nil || !body.structured.numericLabels || body.structured.identifierLabels ||
		len(body.structured.members) != 2 || !slices.Equal(body.structured.logicalSlots, []uint32{1, 0}) {
		t.Fatalf("parse = %v %#v", ok, body.structured)
	}
	if body.structured.members[0].literal == nil || body.structured.members[0].literal.text != "2" ||
		body.structured.members[1].literal == nil || body.structured.members[1].literal.text != "1" {
		t.Fatalf("members = %#v", body.structured.members)
	}
}

func TestNumericFlatNamedMixedLiteralImportBodyLowers(t *testing.T) {
	const library = "right: 2\n"
	const consumer = "Int = Word\n(right) = import(\"lib\")\n" +
		"use = fn() (left: Int, right: Int) { (1: right, 0: 1) }\n"
	p, report := buildSelectiveWithLiteralDefaults(t, "lib", library, consumer)
	fn, ok := functionByName(p, "use")
	if len(report.Diagnostics) != 0 || !ok || len(p.Expressions) != 2 || !p.Valid() {
		t.Fatalf("build failed: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
	assertFlatNamedMixedLiteralImportBody(t, p, fn)
}

func TestNumericFlatNamedMixedLiteralImportMatchesPositional(t *testing.T) {
	const library = "right: 2\n"
	const importLine = "Int = Word\n(right) = import(\"lib\")\n"
	const sig = "(left: Int, right: Int) "
	consumer := importLine +
		"pos = fn() " + sig + "{ (1, right) }\n" +
		"num = fn() " + sig + "{ (1: right, 0: 1) }\n"
	p, report := buildSelectiveWithLiteralDefaults(t, "lib", library, consumer)
	pos, posOK := functionByName(p, "pos")
	num, numOK := functionByName(p, "num")
	if len(report.Diagnostics) != 0 || !posOK || !numOK || !p.Valid() {
		t.Fatalf("build failed: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
	assertFlatNamedMixedLiteralImportBody(t, p, num)
	compareFlatNamedMixedLiteralImportBodies(t, p, pos, p, num)
}

func TestNumericFlatNamedMixedLiteralImportBodyAcceptsReturn(t *testing.T) {
	const library = "right: 2\n"
	const importLine = "Int = Word\n(right) = import(\"lib\")\n"
	for _, body := range []string{
		"{ (1: right, 0: 1) }",
		"{ return (1: right, 0: 1) }",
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

func TestParsedNumericFlatMixedLiteralImportTupleBodyReference(t *testing.T) {
	const consumer = "Int = Word\n(right) = import(\"lib\")\n" +
		"use = fn() (left: Int, right: Int) { (1: right, 0: 1) }\n"
	src := source.NewSource([]byte(consumer), "main.tup")
	module, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	fn := module.TopLevelItems[2].(*ast.FunctionDeclaration)
	files := SourceFileTable{{ID: 2, Path: "main.tup", Module: ModuleFileName{ModuleName: "main"}}}
	owner := parsedFunctionOriginNode(fn, files)
	body, ok := parsedStructuredPositionalTupleBodyReference(fn, owner, files)
	if !ok || body.structured == nil || !body.structured.numericLabels || body.structured.identifierLabels ||
		len(body.structured.members) != 2 || body.structured.members[0].ref == nil || body.structured.members[0].ref.name != "right" ||
		body.structured.members[1].literal == nil || body.structured.members[1].literal.text != "1" ||
		!slices.Equal(body.structured.logicalSlots, []uint32{1, 0}) {
		t.Fatalf("parse = %v %#v", ok, body.structured)
	}
}

func TestNumericFlatPositionalMixedLiteralImportBodyLowers(t *testing.T) {
	const library = "right: 2\n"
	const importLine = "Int = Word\n(right) = import(\"lib\")\n"
	const sig = "(Int, Int) "
	consumer := importLine +
		"pos = fn() " + sig + "{ (1, right) }\n" +
		"num = fn() " + sig + "{ (1: right, 0: 1) }\n"
	p, report := buildSelectiveWithLiteralDefaults(t, "lib", library, consumer)
	pos, posOK := functionByName(p, "pos")
	num, numOK := functionByName(p, "num")
	if len(report.Diagnostics) != 0 || !posOK || !numOK || !p.Valid() {
		t.Fatalf("build failed: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
	assertFlatNamedMixedLiteralImportBody(t, p, num)
	compareFlatNamedMixedLiteralImportBodies(t, p, pos, p, num)
}

func TestNumericFlatPositionalLiteralOnlyBodyLowers(t *testing.T) {
	const importLine = "Int = Word\n"
	const sig = "(Int, Int) "
	consumer := importLine +
		"pos = fn() " + sig + "{ (1, 2) }\n" +
		"num = fn() " + sig + "{ (1: 2, 0: 1) }\n"
	p, report := buildSelectiveWithLiteralDefaults(t, "lib", "", consumer)
	pos, posOK := functionByName(p, "pos")
	num, numOK := functionByName(p, "num")
	if len(report.Diagnostics) != 0 || !posOK || !numOK || !p.Valid() {
		t.Fatalf("build failed: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
	assertFlatNamedLiteralBodyLogicalOrder(t, p, num)
	compareFlatNamedLiteralBodies(t, p, pos, p, num)
}

func buildNumericTupleBody(t *testing.T, provider, library, consumer string) (IndexedProgram, DiagnosticReport) {
	t.Helper()
	names := []string{provider, "main"}
	slices.Sort(names)
	var filenames []string
	parsed := make(map[ModuleID]*ast.Module)
	sources := make(map[FileID]*source.Source)
	for i, name := range names {
		text := library
		if name == "main" {
			text = consumer
		}
		filename := name + ".tup"
		filenames = append(filenames, filename)
		id := ModuleID(i + 1)
		sources[FileID(id)] = source.NewSource([]byte(text), filename)
		var err error
		parsed[id], err = parse.Module(sources[FileID(id)], ast.NewModule(name))
		if err != nil {
			t.Fatal(err)
		}
	}
	p, report, invalid := BuildIndexedProgramWithParsedModulesReport(filenames, CompilationTarget{
		OS: "linux", Architecture: "amd64", PrimaryPath: "main",
	}, PrologConfig{}, parsed, sources)
	if len(invalid) != 0 || !report.Valid() || !p.Valid() {
		t.Fatalf("invalid inputs = %v, report = %+v:\n%s", invalid, report, p.Dump())
	}
	return p, report
}
