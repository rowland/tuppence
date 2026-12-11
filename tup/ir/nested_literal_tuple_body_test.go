package ir

import (
	"slices"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/source"
)

func buildNestedLiteralTupleFunctions(t *testing.T) (IndexedProgram, DiagnosticReport) {
	t.Helper()
	return compileNestedLiteralMain(t, "Int = Word\nwrap = fn() ((Int, Int), Int) { ((1, 2), 3) }\n")
}

func compileNestedLiteralMain(t *testing.T, text string) (IndexedProgram, DiagnosticReport) {
	t.Helper()
	src := source.NewSource([]byte(text), "main.tup")
	module, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	parsed := map[ModuleID]*ast.Module{1: module}
	sources := map[FileID]*source.Source{1: src}
	p, invalid := BuildIndexedProgram([]string{"main.tup"}, CompilationTarget{
		OS: "linux", Architecture: "amd64", PrimaryPath: "main",
	}, PrologConfig{})
	if len(invalid) != 0 {
		t.Fatal(invalid)
	}
	mainID := p.PrimaryModule
	scopeID := ScopeID(mainID)
	mainMod, ok := p.Modules.Find(mainID)
	if !ok {
		t.Fatal("main module missing")
	}
	origin := mainMod.Origin
	wordDecl := DeclID(100)
	newDecl := DeclID(101)
	wordType := TypeID(100)
	newFn := FunctionID(100)
	p.Declarations = append(p.Declarations,
		Declaration{ID: wordDecl, Scope: scopeID, Name: "Word", Kind: DeclType, Exported: true, Origin: origin},
		Declaration{ID: newDecl, Scope: scopeID, Name: "new", Kind: DeclFunction, OwnerType: wordDecl, Origin: origin},
	)
	p.Types = append(p.Types, Type{ID: wordType, Name: "Word", Kind: TypeNominal, Declaration: wordDecl, HomeModule: mainID, Origin: origin})
	p.Functions = append(p.Functions, Function{
		ID: newFn, Declaration: newDecl, Parameters: []FunctionParameter{{Storage: StorageI8}},
		Result: wordType, Storage: StorageI8, Effect: EffectPure, Origin: origin,
	})
	for i := range p.Scopes {
		if p.Scopes[i].ID == scopeID {
			p.Scopes[i].Entries = append(p.Scopes[i].Entries,
				ScopeEntry{Name: "Word", Declaration: wordDecl},
				ScopeEntry{Name: "new", Declaration: newDecl},
			)
		}
	}
	p.LiteralDefaults = LiteralDefaults{Int: wordType, IntConstructor: newFn}
	p.compileParsedModules(parsed)
	return p, p.DiagnosticReport(sources)
}

func buildSelectiveWithLiteralDefaults(t *testing.T, provider, library, consumer string) (IndexedProgram, DiagnosticReport) {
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
	p, invalid := BuildIndexedProgram(filenames, CompilationTarget{
		OS: "linux", Architecture: "amd64", PrimaryPath: "main",
	}, PrologConfig{})
	if len(invalid) != 0 {
		t.Fatal(invalid)
	}
	mainID := p.PrimaryModule
	scopeID := ScopeID(mainID)
	mainMod, ok := p.Modules.Find(mainID)
	if !ok {
		t.Fatal("main module missing")
	}
	origin := mainMod.Origin
	wordDecl := DeclID(100)
	newDecl := DeclID(101)
	wordType := TypeID(100)
	newFn := FunctionID(100)
	p.Declarations = append(p.Declarations,
		Declaration{ID: wordDecl, Scope: scopeID, Name: "Word", Kind: DeclType, Exported: true, Origin: origin},
		Declaration{ID: newDecl, Scope: scopeID, Name: "new", Kind: DeclFunction, OwnerType: wordDecl, Origin: origin},
	)
	p.Types = append(p.Types, Type{ID: wordType, Name: "Word", Kind: TypeNominal, Declaration: wordDecl, HomeModule: mainID, Origin: origin})
	p.Functions = append(p.Functions, Function{
		ID: newFn, Declaration: newDecl, Parameters: []FunctionParameter{{Storage: StorageI8}},
		Result: wordType, Storage: StorageI8, Effect: EffectPure, Origin: origin,
	})
	for i := range p.Scopes {
		if p.Scopes[i].ID == scopeID {
			p.Scopes[i].Entries = append(p.Scopes[i].Entries,
				ScopeEntry{Name: "Word", Declaration: wordDecl},
				ScopeEntry{Name: "new", Declaration: newDecl},
			)
		}
	}
	p.LiteralDefaults = LiteralDefaults{Int: wordType, IntConstructor: newFn}
	p.compileParsedModules(parsed)
	return p, p.DiagnosticReport(sources)
}

func TestNestedLiteralTupleBodyLowers(t *testing.T) {
	p, report := buildNestedLiteralTupleFunctions(t)
	fn, ok := functionByName(p, "wrap")
	if len(report.Diagnostics) != 0 || !ok || len(p.Expressions) != 3 || !p.Valid() {
		t.Fatalf("nested literal tuple body was not lowered: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
	assertNestedLiteralTupleBody(t, p, fn)
}

func TestStructuredNestedLiteralBodyAcceptsReturn(t *testing.T) {
	const prefix = "Int = Word\n"
	for _, body := range []string{
		"{ ((1, 2), 3) }",
		"{ return ((1, 2), 3) }",
	} {
		t.Run(body, func(t *testing.T) {
			text := prefix + "wrap = fn() ((Int, Int), Int) " + body + "\n"
			p, report := compileNestedLiteralMain(t, text)
			fn, ok := functionByName(p, "wrap")
			if len(report.Diagnostics) != 0 || !ok || !p.Valid() {
				t.Fatalf("build failed: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
			}
			assertNestedLiteralTupleBody(t, p, fn)
		})
	}
}

func TestStructuredNestedLiteralReturnMatchesBareBody(t *testing.T) {
	const text = "Int = Word\n" +
		"bare = fn() ((Int, Int), Int) { ((1, 2), 3) }\n" +
		"ret = fn() ((Int, Int), Int) { return ((1, 2), 3) }\n"
	p, report := compileNestedLiteralMain(t, text)
	bare, bareOK := functionByName(p, "bare")
	ret, retOK := functionByName(p, "ret")
	if len(report.Diagnostics) != 0 || !bareOK || !retOK || !p.Valid() {
		t.Fatalf("build failed: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
	assertNestedLiteralTupleBody(t, p, bare)
	assertNestedLiteralTupleBody(t, p, ret)
	if bare.Result != ret.Result {
		t.Fatalf("result mismatch: %v vs %v", bare.Result, ret.Result)
	}
	bareInner := bare.BodyTuple.Nested[0]
	retInner := ret.BodyTuple.Nested[0]
	for i := range bareInner.Members {
		bareExpr, _ := p.Expressions.Find(bareInner.Members[i])
		retExpr, _ := p.Expressions.Find(retInner.Members[i])
		if bareExpr.LiteralText != retExpr.LiteralText || bareExpr.Literal != retExpr.Literal {
			t.Fatalf("inner[%d]: bare=%#v ret=%#v", i, bareExpr, retExpr)
		}
	}
	bareThird, _ := p.Expressions.Find(bare.BodyTuple.Members[1])
	retThird, _ := p.Expressions.Find(ret.BodyTuple.Members[1])
	if bareThird.LiteralText != retThird.LiteralText {
		t.Fatalf("third: bare=%#v ret=%#v", bareThird, retThird)
	}
}

func assertNestedLiteralTupleBody(t *testing.T, p IndexedProgram, fn Function) {
	t.Helper()
	if fn.BodyTuple == nil {
		t.Fatalf("body not lowered: %s", p.Dump())
	}
	result, found := p.Types.Find(fn.Result)
	if !found || result.Kind != TypeTuple || len(result.Elements) != 2 {
		t.Fatalf("result = %#v", result)
	}
	innerResult, innerOK := p.Types.Find(result.Elements[0])
	intSlot := result.Elements[1]
	if !innerOK || innerResult.Kind != TypeTuple || len(innerResult.Elements) != 2 || innerResult.Elements[0] != intSlot || innerResult.Elements[1] != intSlot {
		t.Fatalf("inner result = %#v intSlot=%v", innerResult, intSlot)
	}
	if fn.BodyTuple.Nested == nil || fn.BodyTuple.Nested[0] == nil || fn.BodyTuple.Nested[1] != nil {
		t.Fatalf("outer nested slots = %#v", fn.BodyTuple.Nested)
	}
	inner := fn.BodyTuple.Nested[0]
	if len(inner.Members) != 2 || inner.Nested != nil {
		t.Fatalf("inner body = %#v", inner)
	}
	if fn.BodyTuple.Members[0].Valid() || !fn.BodyTuple.Members[1].Valid() {
		t.Fatalf("outer member expr ids = %#v", fn.BodyTuple.Members)
	}
	innerTexts := []string{"1", "2"}
	for i, id := range inner.Members {
		expr, found := p.Expressions.Find(id)
		if !found || !expr.Literal.Valid() || expr.Literal != LiteralInteger || expr.LiteralText != innerTexts[i] {
			t.Fatalf("inner[%d] expr = %#v want literal %q", i, expr, innerTexts[i])
		}
	}
	outerThird, _ := p.Expressions.Find(fn.BodyTuple.Members[1])
	if outerThird.LiteralText != "3" {
		t.Fatalf("third literal = %#v", outerThird)
	}
}

func TestMixedNestedLiteralImportBodyLowers(t *testing.T) {
	const library = "right: 2\nthird: 3\n"
	const consumer = "Int = Word\n(right, third) = import(\"lib\")\n" +
		"use = fn() ((Int, Int), Int) { ((1, right), third) }\n"
	p, report := buildSelectiveWithLiteralDefaults(t, "lib", library, consumer)
	fn, ok := functionByName(p, "use")
	if len(report.Diagnostics) != 0 || !ok || !p.Valid() {
		t.Fatalf("build failed: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
	assertMixedNestedLiteralImportBody(t, p, fn)
}

func TestMixedNestedLiteralImportBodyAcceptsReturn(t *testing.T) {
	const library = "right: 2\nthird: 3\n"
	const importLine = "Int = Word\n(right, third) = import(\"lib\")\n"
	for _, body := range []string{
		"{ ((1, right), third) }",
		"{ return ((1, right), third) }",
	} {
		t.Run(body, func(t *testing.T) {
			consumer := importLine + "use = fn() ((Int, Int), Int) " + body + "\n"
			p, report := buildSelectiveWithLiteralDefaults(t, "lib", library, consumer)
			fn, ok := functionByName(p, "use")
			if len(report.Diagnostics) != 0 || !ok || !p.Valid() {
				t.Fatalf("build failed: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
			}
			assertMixedNestedLiteralImportBody(t, p, fn)
		})
	}
}

func TestMixedNestedLiteralImportReturnMatchesBareBody(t *testing.T) {
	const library = "right: 2\nthird: 3\n"
	const consumer = "Int = Word\n(right, third) = import(\"lib\")\n" +
		"bare = fn() ((Int, Int), Int) { ((1, right), third) }\n" +
		"ret = fn() ((Int, Int), Int) { return ((1, right), third) }\n"
	p, report := buildSelectiveWithLiteralDefaults(t, "lib", library, consumer)
	bare, bareOK := functionByName(p, "bare")
	ret, retOK := functionByName(p, "ret")
	if len(report.Diagnostics) != 0 || !bareOK || !retOK || !p.Valid() {
		t.Fatalf("build failed: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
	assertMixedNestedLiteralImportBody(t, p, bare)
	assertMixedNestedLiteralImportBody(t, p, ret)
	if bare.Result != ret.Result {
		t.Fatalf("result mismatch: %v vs %v", bare.Result, ret.Result)
	}
	compareMixedNestedBodyMembers(t, p, bare, ret)
}

func compareMixedNestedBodyMembers(t *testing.T, p IndexedProgram, bare, ret Function) {
	t.Helper()
	compareMixedNestedBodyMembersAcross(t, p, bare, ret)
}

func mixedInnerLiteralAndRight(p IndexedProgram, inner *TupleBody) (ReferenceExpr, ReferenceExpr) {
	var lit, right ReferenceExpr
	for _, id := range inner.Members {
		if !id.Valid() {
			continue
		}
		expr, found := p.Expressions.Find(id)
		if !found {
			continue
		}
		if expr.Literal.Valid() && expr.Literal == LiteralInteger {
			lit = expr
		}
		if expr.Name == "right" {
			right = expr
		}
	}
	return lit, right
}

func compareMixedNestedBodyMembersAcross(t *testing.T, p IndexedProgram, a, b Function) {
	t.Helper()
	aInner := decomposedNestedInnerSlot(a.BodyTuple)
	bInner := decomposedNestedInnerSlot(b.BodyTuple)
	if aInner == nil || bInner == nil {
		t.Fatalf("inner missing: a=%#v b=%#v", aInner, bInner)
	}
	aLit, aRight := mixedInnerLiteralAndRight(p, aInner)
	bLit, bRight := mixedInnerLiteralAndRight(p, bInner)
	if aLit.LiteralText != bLit.LiteralText || aLit.Literal != bLit.Literal ||
		aRight.Declaration != bRight.Declaration || aRight.Name != bRight.Name {
		t.Fatalf("inner: a lit=%#v right=%#v b lit=%#v right=%#v", aLit, aRight, bLit, bRight)
	}
	aThird, _ := p.Expressions.Find(outerTupleScalarMember(a.BodyTuple))
	bThird, _ := p.Expressions.Find(outerTupleScalarMember(b.BodyTuple))
	if aThird.Declaration != bThird.Declaration || aThird.Name != bThird.Name {
		t.Fatalf("third ref: a=%#v b=%#v", aThird, bThird)
	}
}

func decomposedNestedInnerSlot(body *TupleBody) *TupleBody {
	if body == nil || body.Nested == nil {
		return nil
	}
	for _, nested := range body.Nested {
		if nested != nil {
			return nested
		}
	}
	return nil
}

func outerTupleScalarMember(body *TupleBody) ExprID {
	if body == nil {
		return 0
	}
	for i, id := range body.Members {
		if !id.Valid() {
			continue
		}
		if body.Nested != nil && i < len(body.Nested) && body.Nested[i] != nil {
			continue
		}
		return id
	}
	return 0
}

func assertMixedNestedLiteralImportBody(t *testing.T, p IndexedProgram, fn Function) {
	t.Helper()
	if fn.BodyTuple == nil {
		t.Fatalf("body not lowered: %s", p.Dump())
	}
	inner := decomposedNestedInnerSlot(fn.BodyTuple)
	if inner == nil || len(inner.Members) != 2 || inner.Nested != nil {
		t.Fatalf("inner layout = %#v nested=%#v", inner, fn.BodyTuple.Nested)
	}
	var lit, rightExpr ReferenceExpr
	for _, id := range inner.Members {
		if !id.Valid() {
			continue
		}
		expr, found := p.Expressions.Find(id)
		if !found {
			continue
		}
		if expr.Literal.Valid() && expr.Literal == LiteralInteger {
			lit = expr
		}
		if expr.Name == "right" {
			rightExpr = expr
		}
	}
	if !lit.Literal.Valid() || lit.LiteralText != "1" {
		t.Fatalf("inner literal = %#v", lit)
	}
	rightDecl := declarationByName(p, "right")
	if rightExpr.Declaration != rightDecl.ID || rightExpr.Name != "right" {
		t.Fatalf("inner right = %#v", rightExpr)
	}
	if inner.LogicalSlots != nil && !slices.Equal(inner.LogicalSlots, []uint32{1, 0}) {
		t.Fatalf("inner logical slots = %#v", inner.LogicalSlots)
	}
	thirdDecl := declarationByName(p, "third")
	thirdExpr, found := p.Expressions.Find(outerTupleScalarMember(fn.BodyTuple))
	if !found || thirdExpr.Declaration != thirdDecl.ID || thirdExpr.Name != "third" {
		t.Fatalf("outer third = %#v", thirdExpr)
	}
}

func TestNumericStructuredMixedNestedBodyLowers(t *testing.T) {
	const library = "right: 2\nthird: 3\n"
	const consumer = "Int = Word\n(right, third) = import(\"lib\")\n" +
		"use = fn() ((Int, Int), Int) { (1: third, 0: (1: right, 0: 1)) }\n"
	p, report := buildSelectiveWithLiteralDefaults(t, "lib", library, consumer)
	fn, ok := functionByName(p, "use")
	if len(report.Diagnostics) != 0 || !ok || !p.Valid() {
		t.Fatalf("build failed: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
	assertMixedNestedLiteralImportBody(t, p, fn)
}

func TestNumericStructuredMixedNestedMatchesPositional(t *testing.T) {
	const library = "right: 2\nthird: 3\n"
	const importLine = "Int = Word\n(right, third) = import(\"lib\")\n"
	positional, reportPos := buildSelectiveWithLiteralDefaults(t, "lib", library, importLine+
		"pos = fn() ((Int, Int), Int) { ((1, right), third) }\n")
	numeric, reportNum := buildSelectiveWithLiteralDefaults(t, "lib", library, importLine+
		"num = fn() ((Int, Int), Int) { (1: third, 0: (1: right, 0: 1)) }\n")
	pos, posOK := functionByName(positional, "pos")
	num, numOK := functionByName(numeric, "num")
	if len(reportPos.Diagnostics) != 0 || len(reportNum.Diagnostics) != 0 || !posOK || !numOK || !positional.Valid() || !numeric.Valid() {
		t.Fatalf("build failed: pos=%+v num=%+v", reportPos.Diagnostics, reportNum.Diagnostics)
	}
	if pos.Result != num.Result {
		t.Fatalf("result mismatch: %v vs %v", pos.Result, num.Result)
	}
	assertMixedNestedLiteralImportBody(t, positional, pos)
	assertMixedNestedLiteralImportBody(t, numeric, num)
	compareMixedNestedBodyMembers(t, positional, pos, num)
}

func TestNumericStructuredMixedNestedBodyAcceptsReturn(t *testing.T) {
	const library = "right: 2\nthird: 3\n"
	const importLine = "Int = Word\n(right, third) = import(\"lib\")\n"
	for _, body := range []string{
		"{ (1: third, 0: (1: right, 0: 1)) }",
		"{ return (1: third, 0: (1: right, 0: 1)) }",
	} {
		t.Run(body, func(t *testing.T) {
			consumer := importLine + "use = fn() ((Int, Int), Int) " + body + "\n"
			p, report := buildSelectiveWithLiteralDefaults(t, "lib", library, consumer)
			fn, ok := functionByName(p, "use")
			if len(report.Diagnostics) != 0 || !ok || !p.Valid() {
				t.Fatalf("build failed: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
			}
			assertMixedNestedLiteralImportBody(t, p, fn)
		})
	}
}

func TestParsedNumericStructuredNestedTupleBodyReference(t *testing.T) {
	const consumer = "Int = Word\n(right, third) = import(\"lib\")\n" +
		"use = fn() ((Int, Int), Int) { (1: third, 0: (1: right, 0: 1)) }\n"
	src := source.NewSource([]byte(consumer), "main.tup")
	module, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	fn := module.TopLevelItems[2].(*ast.FunctionDeclaration)
	files := SourceFileTable{{ID: 2, Path: "main.tup", Module: ModuleFileName{ModuleName: "main"}}}
	owner := parsedFunctionOriginNode(fn, files)
	body, ok := parsedPositionalTupleBodyReference(fn, owner, files)
	if !ok || body.structured == nil || len(body.structured.members) != 2 {
		t.Fatalf("parse = %v %#v", ok, body)
	}
	if body.structured.members[0].ref == nil || body.structured.members[0].ref.name != "third" ||
		body.structured.members[1].nested == nil {
		t.Fatalf("outer members = %#v", body.structured.members)
	}
	if !slices.Equal(body.structured.logicalSlots, []uint32{1, 0}) {
		t.Fatalf("outer logical slots = %#v", body.structured.logicalSlots)
	}
	inner := body.structured.members[1].nested
	if len(inner.members) != 2 || inner.members[0].ref == nil || inner.members[0].ref.name != "right" ||
		inner.members[1].literal == nil || inner.members[1].literal.text != "1" ||
		!slices.Equal(inner.logicalSlots, []uint32{1, 0}) {
		t.Fatalf("inner = %#v", inner)
	}
}

func TestNumericStructuredImportOnlyNestedBodyLowers(t *testing.T) {
	const library = "left: 1\nright: 2\nthird: 3\n"
	const consumer = "Int: type ()\n(left, right, third) = import(\"lib\")\n" +
		"use = fn() ((Int, Int), Int) { (1: third, 0: (1: right, 0: left)) }\n"
	p, report := buildSelectiveFunctions(t, "lib", library, consumer)
	fn, ok := functionByName(p, "use")
	if len(report.Diagnostics) != 0 || !ok || len(p.Expressions) != 3 || !p.Valid() {
		t.Fatalf("build failed: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
	assertNumericDecomposedNestedImportBody(t, p, fn)
}

func TestNumericStructuredImportOnlyMatchesPositional(t *testing.T) {
	const library = "left: 1\nright: 2\nthird: 3\n"
	const importLine = "Int: type ()\n(left, right, third) = import(\"lib\")\n"
	positional, reportPos := buildSelectiveFunctions(t, "lib", library, importLine+
		"pos = fn() ((Int, Int), Int) { ((left, right), third) }\n")
	numeric, reportNum := buildSelectiveFunctions(t, "lib", library, importLine+
		"num = fn() ((Int, Int), Int) { (1: third, 0: (1: right, 0: left)) }\n")
	pos, posOK := functionByName(positional, "pos")
	num, numOK := functionByName(numeric, "num")
	if len(reportPos.Diagnostics) != 0 || len(reportNum.Diagnostics) != 0 || !posOK || !numOK || !positional.Valid() || !numeric.Valid() {
		t.Fatalf("build failed: pos=%+v num=%+v", reportPos.Diagnostics, reportNum.Diagnostics)
	}
	if pos.Result != num.Result {
		t.Fatalf("result mismatch: %v vs %v", pos.Result, num.Result)
	}
	assertDecomposedNestedImportBody(t, positional, pos)
	assertNumericDecomposedNestedImportBody(t, numeric, num)
	compareDecomposedImportBodiesByName(t, positional, pos, numeric, num)
}

func TestNumericStructuredImportOnlyBodyAcceptsReturn(t *testing.T) {
	const library = "left: 1\nright: 2\nthird: 3\n"
	const importLine = "Int: type ()\n(left, right, third) = import(\"lib\")\n"
	for _, body := range []string{
		"{ (1: third, 0: (1: right, 0: left)) }",
		"{ return (1: third, 0: (1: right, 0: left)) }",
	} {
		t.Run(body, func(t *testing.T) {
			consumer := importLine + "use = fn() ((Int, Int), Int) " + body + "\n"
			p, report := buildSelectiveFunctions(t, "lib", library, consumer)
			fn, ok := functionByName(p, "use")
			if len(report.Diagnostics) != 0 || !ok || !p.Valid() {
				t.Fatalf("build failed: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
			}
			assertNumericDecomposedNestedImportBody(t, p, fn)
		})
	}
}

func TestParsedNumericStructuredImportOnlyNestedTupleBodyReference(t *testing.T) {
	const consumer = "Int: type ()\n(left, right, third) = import(\"lib\")\n" +
		"use = fn() ((Int, Int), Int) { (1: third, 0: (1: right, 0: left)) }\n"
	src := source.NewSource([]byte(consumer), "main.tup")
	module, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	fn := module.TopLevelItems[2].(*ast.FunctionDeclaration)
	files := SourceFileTable{{ID: 2, Path: "main.tup", Module: ModuleFileName{ModuleName: "main"}}}
	owner := parsedFunctionOriginNode(fn, files)
	body, ok := parsedPositionalTupleBodyReference(fn, owner, files)
	if !ok || body.structured == nil || len(body.structured.members) != 2 {
		t.Fatalf("parse = %v %#v", ok, body)
	}
	if body.structured.members[0].ref == nil || body.structured.members[0].ref.name != "third" ||
		body.structured.members[1].nested == nil ||
		!slices.Equal(body.structured.logicalSlots, []uint32{1, 0}) {
		t.Fatalf("outer = %#v", body.structured)
	}
	inner := body.structured.members[1].nested
	if len(inner.members) != 2 || inner.members[0].ref == nil || inner.members[0].ref.name != "right" ||
		inner.members[1].ref == nil || inner.members[1].ref.name != "left" ||
		!slices.Equal(inner.logicalSlots, []uint32{1, 0}) {
		t.Fatalf("inner = %#v", inner)
	}
}

func TestNestedImportReferenceTupleBodyLowers(t *testing.T) {
	const library = "left: 1\nright: 2\nthird: 3\n"
	const consumer = "Int: type ()\n(left, right, third) = import(\"lib\")\n" +
		"use = fn() ((Int, Int), Int) { ((left, right), third) }\n"
	p, report := buildSelectiveFunctions(t, "lib", library, consumer)
	fn, ok := functionByName(p, "use")
	if len(report.Diagnostics) != 0 || !ok || len(p.Expressions) != 3 || !p.Valid() {
		t.Fatalf("nested import reference tuple body was not lowered: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
	assertDecomposedNestedImportBody(t, p, fn)
}

func TestStructuredDecomposedImportBodyAcceptsReturn(t *testing.T) {
	const library = "left: 1\nright: 2\nthird: 3\n"
	const importLine = "Int: type ()\n(left, right, third) = import(\"lib\")\n"
	for _, body := range []string{
		"{ ((left, right), third) }",
		"{ return ((left, right), third) }",
	} {
		t.Run(body, func(t *testing.T) {
			consumer := importLine + "use = fn() ((Int, Int), Int) " + body + "\n"
			p, report := buildSelectiveFunctions(t, "lib", library, consumer)
			fn, ok := functionByName(p, "use")
			if len(report.Diagnostics) != 0 || !ok || !p.Valid() {
				t.Fatalf("build failed: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
			}
			assertDecomposedNestedImportBody(t, p, fn)
		})
	}
}

func TestStructuredDecomposedImportReturnMatchesBareBody(t *testing.T) {
	const library = "left: 1\nright: 2\nthird: 3\n"
	const consumer = "Int: type ()\n(left, right, third) = import(\"lib\")\n" +
		"bare = fn() ((Int, Int), Int) { ((left, right), third) }\n" +
		"ret = fn() ((Int, Int), Int) { return ((left, right), third) }\n"
	p, report := buildSelectiveFunctions(t, "lib", library, consumer)
	bare, bareOK := functionByName(p, "bare")
	ret, retOK := functionByName(p, "ret")
	if len(report.Diagnostics) != 0 || !bareOK || !retOK || !p.Valid() {
		t.Fatalf("build failed: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
	assertDecomposedNestedImportBody(t, p, bare)
	assertDecomposedNestedImportBody(t, p, ret)
	if bare.Result != ret.Result {
		t.Fatalf("result mismatch: %v vs %v", bare.Result, ret.Result)
	}
	bareInner := bare.BodyTuple.Nested[0]
	retInner := ret.BodyTuple.Nested[0]
	for i := range bareInner.Members {
		bareExpr, _ := p.Expressions.Find(bareInner.Members[i])
		retExpr, _ := p.Expressions.Find(retInner.Members[i])
		if bareExpr.Declaration != retExpr.Declaration || bareExpr.Name != retExpr.Name {
			t.Fatalf("inner[%d]: bare=%#v ret=%#v", i, bareExpr, retExpr)
		}
	}
	bareThird, _ := p.Expressions.Find(bare.BodyTuple.Members[1])
	retThird, _ := p.Expressions.Find(ret.BodyTuple.Members[1])
	if bareThird.Declaration != retThird.Declaration || bareThird.Name != retThird.Name {
		t.Fatalf("third: bare=%#v ret=%#v", bareThird, retThird)
	}
}

func nestedImportRefByName(p IndexedProgram, body *TupleBody, name string) (ReferenceExpr, bool) {
	if body == nil {
		return ReferenceExpr{}, false
	}
	collect := func(tb *TupleBody) (ReferenceExpr, bool) {
		if tb == nil {
			return ReferenceExpr{}, false
		}
		for _, id := range tb.Members {
			if !id.Valid() {
				continue
			}
			expr, found := p.Expressions.Find(id)
			if found && expr.Name == name {
				return expr, true
			}
		}
		return ReferenceExpr{}, false
	}
	if expr, ok := collect(body); ok {
		return expr, true
	}
	if inner := decomposedNestedInnerSlot(body); inner != nil {
		return collect(inner)
	}
	return ReferenceExpr{}, false
}

func compareDecomposedImportBodiesByName(t *testing.T, pPos IndexedProgram, pos Function, pNum IndexedProgram, num Function) {
	t.Helper()
	for _, name := range []string{"left", "right", "third"} {
		posExpr, posOK := nestedImportRefByName(pPos, pos.BodyTuple, name)
		numExpr, numOK := nestedImportRefByName(pNum, num.BodyTuple, name)
		if !posOK || !numOK || posExpr.Declaration != numExpr.Declaration || posExpr.Name != numExpr.Name {
			t.Fatalf("%q: pos=%#v ok=%v num=%#v ok=%v", name, posExpr, posOK, numExpr, numOK)
		}
	}
}

func assertNumericDecomposedNestedImportBody(t *testing.T, p IndexedProgram, fn Function) {
	t.Helper()
	if fn.BodyTuple == nil {
		t.Fatalf("body not lowered: bodyTuple=%#v\n%s", fn.BodyTuple, p.Dump())
	}
	inner := decomposedNestedInnerSlot(fn.BodyTuple)
	if inner == nil || len(inner.Members) != 2 || inner.Nested != nil {
		t.Fatalf("inner layout = %#v nested=%#v", inner, fn.BodyTuple.Nested)
	}
	if !slices.Equal(inner.LogicalSlots, []uint32{1, 0}) {
		t.Fatalf("inner logical slots = %#v", inner.LogicalSlots)
	}
	if !slices.Equal(fn.BodyTuple.LogicalSlots, []uint32{1, 0}) {
		t.Fatalf("outer logical slots = %#v", fn.BodyTuple.LogicalSlots)
	}
	for _, name := range []string{"left", "right"} {
		decl := declarationByName(p, name)
		expr, found := nestedImportRefByName(p, fn.BodyTuple, name)
		if !found || expr.Declaration != decl.ID || expr.Name != name {
			t.Fatalf("inner ref %q = %#v found=%v", name, expr, found)
		}
	}
	thirdDecl := declarationByName(p, "third")
	thirdExpr, found := nestedImportRefByName(p, fn.BodyTuple, "third")
	if !found || thirdExpr.Declaration != thirdDecl.ID || thirdExpr.Name != "third" {
		t.Fatalf("third ref = %#v found=%v", thirdExpr, found)
	}
}

func assertDecomposedNestedImportBody(t *testing.T, p IndexedProgram, fn Function) {
	t.Helper()
	if fn.BodyTuple == nil {
		t.Fatalf("body not lowered: bodyTuple=%#v\n%s", fn.BodyTuple, p.Dump())
	}
	inner := decomposedNestedInnerSlot(fn.BodyTuple)
	if inner == nil || len(inner.Members) != 2 || inner.Nested != nil {
		t.Fatalf("inner layout = %#v", inner)
	}
	nestedSlots := 0
	scalarMembers := 0
	for i, id := range fn.BodyTuple.Members {
		if fn.BodyTuple.Nested != nil && i < len(fn.BodyTuple.Nested) && fn.BodyTuple.Nested[i] != nil {
			nestedSlots++
			continue
		}
		if id.Valid() {
			scalarMembers++
		}
	}
	if nestedSlots != 1 || scalarMembers != 1 {
		t.Fatalf("outer layout nested=%d scalar=%d members=%#v nested=%#v", nestedSlots, scalarMembers, fn.BodyTuple.Members, fn.BodyTuple.Nested)
	}
	for _, name := range []string{"left", "right", "third"} {
		decl := declarationByName(p, name)
		expr, found := nestedImportRefByName(p, fn.BodyTuple, name)
		if !found || expr.Declaration != decl.ID || expr.Name != name {
			t.Fatalf("ref %q = %#v found=%v", name, expr, found)
		}
	}
}

func TestWholeSlotNestedIntegerTupleExportLowers(t *testing.T) {
	const library = "pair: (1: 20, 0: 10)\nthird: 3\n"
	const consumer = "Int: type ()\n(pair, third) = import(\"lib\")\n" +
		"use = fn() ((Int, Int), Int) { ((pair), third) }\n"
	p, report := buildSelectiveFunctions(t, "lib", library, consumer)
	fn, ok := functionByName(p, "use")
	if len(report.Diagnostics) != 0 || !ok || fn.BodyTuple == nil || len(p.Expressions) != 2 || !p.Valid() {
		t.Fatalf("whole-slot nested integer tuple export was not lowered: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
	if fn.BodyTuple.Nested != nil {
		t.Fatalf("expected flattened outer members, got nested = %#v", fn.BodyTuple.Nested)
	}
	pairDecl := declarationByName(p, "pair")
	thirdDecl := declarationByName(p, "third")
	pairExpr, _ := p.Expressions.Find(fn.BodyTuple.Members[0])
	thirdExpr, _ := p.Expressions.Find(fn.BodyTuple.Members[1])
	if pairExpr.Declaration != pairDecl.ID || pairExpr.Name != "pair" ||
		thirdExpr.Declaration != thirdDecl.ID || thirdExpr.Name != "third" {
		t.Fatalf("refs = %#v %#v", pairExpr, thirdExpr)
	}
}

func TestStructuredWholeSlotBodyAcceptsReturn(t *testing.T) {
	const library = "pair: (1: 20, 0: 10)\nthird: 3\n"
	const importLine = "Int: type ()\n(pair, third) = import(\"lib\")\n"
	for _, body := range []string{
		"{ ((pair), third) }",
		"{ return ((pair), third) }",
	} {
		t.Run(body, func(t *testing.T) {
			consumer := importLine + "use = fn() ((Int, Int), Int) " + body + "\n"
			p, report := buildSelectiveFunctions(t, "lib", library, consumer)
			fn, ok := functionByName(p, "use")
			if len(report.Diagnostics) != 0 || !ok || fn.BodyTuple == nil || len(p.Expressions) != 2 || !p.Valid() {
				t.Fatalf("structured whole-slot body was not lowered: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
			}
			if fn.BodyTuple.Nested != nil || fn.BodyTuple.LogicalSlots != nil {
				t.Fatalf("body shape = %#v", fn.BodyTuple)
			}
			decls, names := bodyTupleMemberTargets(p, fn.BodyTuple)
			if len(decls) != 2 || names[0] != "pair" || names[1] != "third" ||
				decls[0] != declarationByName(p, "pair").ID || decls[1] != declarationByName(p, "third").ID {
				t.Fatalf("targets = %#v %q", decls, names)
			}
		})
	}
}

func TestStructuredWholeSlotReturnMatchesBareBody(t *testing.T) {
	const library = "pair: (1: 20, 0: 10)\nthird: 3\n"
	const consumer = "Int: type ()\n(pair, third) = import(\"lib\")\n" +
		"bare = fn() ((Int, Int), Int) { ((pair), third) }\n" +
		"ret = fn() ((Int, Int), Int) { return ((pair), third) }\n"
	p, report := buildSelectiveFunctions(t, "lib", library, consumer)
	bare, bareOK := functionByName(p, "bare")
	ret, retOK := functionByName(p, "ret")
	if len(report.Diagnostics) != 0 || !bareOK || !retOK || !p.Valid() {
		t.Fatalf("build failed: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
	bareDecls, bareNames := bodyTupleMemberTargets(p, bare.BodyTuple)
	retDecls, retNames := bodyTupleMemberTargets(p, ret.BodyTuple)
	if bare.Result != ret.Result {
		t.Fatalf("result mismatch: %v vs %v", bare.Result, ret.Result)
	}
	for i := range bareDecls {
		if bareDecls[i] != retDecls[i] || bareNames[i] != retNames[i] {
			t.Fatalf("slot %d: bare=%v %q ret=%v %q", i, bareDecls[i], bareNames[i], retDecls[i], retNames[i])
		}
	}
}

func TestStructuredWholeSlotMatchesFlatPositionalBody(t *testing.T) {
	const library = "pair: (1: 20, 0: 10)\nthird: 3\n"
	const consumer = "Int: type ()\n(pair, third) = import(\"lib\")\n" +
		"flat = fn() ((Int, Int), Int) { (pair, third) }\n" +
		"nested = fn() ((Int, Int), Int) { ((pair), third) }\n"
	p, report := buildSelectiveFunctions(t, "lib", library, consumer)
	flat, flatOK := functionByName(p, "flat")
	nested, nestedOK := functionByName(p, "nested")
	if len(report.Diagnostics) != 0 || !flatOK || !nestedOK || !p.Valid() {
		t.Fatalf("build failed: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
	flatDecls, flatNames := bodyTupleMemberTargets(p, flat.BodyTuple)
	nestedDecls, nestedNames := bodyTupleMemberTargets(p, nested.BodyTuple)
	if flat.Result != nested.Result || len(flatDecls) != 2 || len(nestedDecls) != 2 {
		t.Fatalf("result or arity: flat=%v nested=%v flatBody=%#v nestedBody=%#v", flat.Result, nested.Result, flat.BodyTuple, nested.BodyTuple)
	}
	if flat.BodyTuple == nil || nested.BodyTuple == nil ||
		flat.BodyTuple.Nested != nil || nested.BodyTuple.Nested != nil ||
		flat.BodyTuple.LogicalSlots != nil || nested.BodyTuple.LogicalSlots != nil {
		t.Fatalf("body shape mismatch: flat=%#v nested=%#v", flat.BodyTuple, nested.BodyTuple)
	}
	for i := range flatDecls {
		if flatDecls[i] != nestedDecls[i] || flatNames[i] != nestedNames[i] {
			t.Fatalf("slot %d: flat=%v %q nested=%v %q", i, flatDecls[i], flatNames[i], nestedDecls[i], nestedNames[i])
		}
	}
}

func bodyTupleMemberTargets(p IndexedProgram, body *TupleBody) ([]DeclID, []string) {
	if body == nil {
		return nil, nil
	}
	decls := make([]DeclID, len(body.Members))
	names := make([]string, len(body.Members))
	for i, id := range body.Members {
		expr, ok := p.Expressions.Find(id)
		if !ok {
			return nil, nil
		}
		decls[i] = expr.Declaration
		names[i] = expr.Name
	}
	return decls, names
}

func bodyTupleMemberTargetsLogical(p IndexedProgram, body *TupleBody) ([]DeclID, []string) {
	if body == nil {
		return nil, nil
	}
	n := len(body.Members)
	decls := make([]DeclID, n)
	names := make([]string, n)
	for logical := range n {
		source := logical
		if body.LogicalSlots != nil {
			source = int(body.LogicalSlots[logical])
		}
		if source < 0 || source >= n {
			return nil, nil
		}
		expr, ok := p.Expressions.Find(body.Members[source])
		if !ok {
			return nil, nil
		}
		decls[logical] = expr.Declaration
		names[logical] = expr.Name
	}
	return decls, names
}

func assertFlattenedPairThirdWholeSlotBody(t *testing.T, p IndexedProgram, fn Function, numericLabeled bool) {
	t.Helper()
	if fn.BodyTuple == nil {
		t.Fatalf("body not lowered: %s", p.Dump())
	}
	if fn.BodyTuple.Nested != nil || len(p.Expressions) != 2 {
		t.Fatalf("expected flattened whole-slot body, got %#v exprs=%d", fn.BodyTuple, len(p.Expressions))
	}
	if numericLabeled {
		if !slices.Equal(fn.BodyTuple.LogicalSlots, []uint32{1, 0}) {
			t.Fatalf("logical slots = %#v", fn.BodyTuple.LogicalSlots)
		}
	} else if fn.BodyTuple.LogicalSlots != nil {
		t.Fatalf("positional whole-slot should not have logical slots: %#v", fn.BodyTuple.LogicalSlots)
	}
	decls, names := bodyTupleMemberTargetsLogical(p, fn.BodyTuple)
	pairDecl := declarationByName(p, "pair")
	thirdDecl := declarationByName(p, "third")
	if len(decls) != 2 || names[0] != "pair" || names[1] != "third" ||
		decls[0] != pairDecl.ID || decls[1] != thirdDecl.ID {
		t.Fatalf("logical targets = decls %#v names %q", decls, names)
	}
}

func TestNumericStructuredWholeSlotNestedBodyLowers(t *testing.T) {
	const library = "pair: (1: 20, 0: 10)\nthird: 3\n"
	const consumer = "Int: type ()\n(pair, third) = import(\"lib\")\n" +
		"use = fn() ((Int, Int), Int) { (1: third, 0: (pair)) }\n"
	p, report := buildSelectiveFunctions(t, "lib", library, consumer)
	fn, ok := functionByName(p, "use")
	if len(report.Diagnostics) != 0 || !ok || !p.Valid() {
		t.Fatalf("build failed: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
	assertFlattenedPairThirdWholeSlotBody(t, p, fn, true)
}

func TestNumericStructuredWholeSlotMatchesPositionalNested(t *testing.T) {
	const library = "pair: (1: 20, 0: 10)\nthird: 3\n"
	const importLine = "Int: type ()\n(pair, third) = import(\"lib\")\n"
	nested, reportNested := buildSelectiveFunctions(t, "lib", library, importLine+
		"nested = fn() ((Int, Int), Int) { ((pair), third) }\n")
	numeric, reportNum := buildSelectiveFunctions(t, "lib", library, importLine+
		"num = fn() ((Int, Int), Int) { (1: third, 0: (pair)) }\n")
	nestedFn, nestedOK := functionByName(nested, "nested")
	numFn, numOK := functionByName(numeric, "num")
	if len(reportNested.Diagnostics) != 0 || len(reportNum.Diagnostics) != 0 || !nestedOK || !numOK ||
		!nested.Valid() || !numeric.Valid() {
		t.Fatalf("build failed")
	}
	assertFlattenedPairThirdWholeSlotBody(t, nested, nestedFn, false)
	assertFlattenedPairThirdWholeSlotBody(t, numeric, numFn, true)
	nDecls, nNames := bodyTupleMemberTargetsLogical(nested, nestedFn.BodyTuple)
	numDecls, numNames := bodyTupleMemberTargetsLogical(numeric, numFn.BodyTuple)
	for i := range nDecls {
		if nDecls[i] != numDecls[i] || nNames[i] != numNames[i] {
			t.Fatalf("slot %d: nested=%v %q numeric=%v %q", i, nDecls[i], nNames[i], numDecls[i], numNames[i])
		}
	}
}

func TestNumericFlatWholeSlotPairMatchesGroupedNested(t *testing.T) {
	const library = "pair: (1: 20, 0: 10)\nthird: 3\n"
	const importLine = "Int: type ()\n(pair, third) = import(\"lib\")\n"
	grouped, reportG := buildSelectiveFunctions(t, "lib", library, importLine+
		"grouped = fn() ((Int, Int), Int) { (1: third, 0: (pair)) }\n")
	flatNum, reportF := buildSelectiveFunctions(t, "lib", library, importLine+
		"flatNum = fn() ((Int, Int), Int) { (1: third, 0: pair) }\n")
	gFn, gOK := functionByName(grouped, "grouped")
	fFn, fOK := functionByName(flatNum, "flatNum")
	if len(reportG.Diagnostics) != 0 || len(reportF.Diagnostics) != 0 || !gOK || !fOK || !grouped.Valid() || !flatNum.Valid() {
		t.Fatalf("build failed")
	}
	assertFlattenedPairThirdWholeSlotBody(t, grouped, gFn, true)
	assertFlattenedPairThirdWholeSlotBody(t, flatNum, fFn, true)
	gDecls, gNames := bodyTupleMemberTargetsLogical(grouped, gFn.BodyTuple)
	fDecls, fNames := bodyTupleMemberTargetsLogical(flatNum, fFn.BodyTuple)
	for i := range gDecls {
		if gDecls[i] != fDecls[i] || gNames[i] != fNames[i] {
			t.Fatalf("slot %d: grouped=%v %q flatNum=%v %q", i, gDecls[i], gNames[i], fDecls[i], fNames[i])
		}
	}
}

func TestNumericStructuredWholeSlotBodyAcceptsReturn(t *testing.T) {
	const library = "pair: (1: 20, 0: 10)\nthird: 3\n"
	const importLine = "Int: type ()\n(pair, third) = import(\"lib\")\n"
	for _, body := range []string{
		"{ (1: third, 0: (pair)) }",
		"{ return (1: third, 0: (pair)) }",
	} {
		t.Run(body, func(t *testing.T) {
			consumer := importLine + "use = fn() ((Int, Int), Int) " + body + "\n"
			p, report := buildSelectiveFunctions(t, "lib", library, consumer)
			fn, ok := functionByName(p, "use")
			if len(report.Diagnostics) != 0 || !ok || !p.Valid() {
				t.Fatalf("build failed: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
			}
			assertFlattenedPairThirdWholeSlotBody(t, p, fn, true)
		})
	}
}

func TestParsedNumericWholeSlotPairTupleBodyReference(t *testing.T) {
	const consumer = "Int: type ()\n(pair, third) = import(\"lib\")\n" +
		"use = fn() ((Int, Int), Int) { (1: third, 0: (pair)) }\n"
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
		!slices.Equal(body.logicalSlots, []uint32{1, 0}) {
		t.Fatalf("parse = %v %#v", ok, body)
	}
	if body.members[0].name != "third" || body.members[1].name != "pair" {
		t.Fatalf("members = %#v", body.members)
	}
}

func TestIntegerTupleExportInDecomposedNestedInnerSlotPublishesNoBody(t *testing.T) {
	const library = "pair: (1: 20, 0: 10)\nleft: 1\nthird: 3\n"
	const consumer = "Int: type ()\n(pair, left, third) = import(\"lib\")\n" +
		"use = fn() ((Int, Int), Int) { ((pair, left), third) }\n"
	p, report := buildSelectiveFunctions(t, "lib", library, consumer)
	fn, ok := functionByName(p, "use")
	if !ok || fn.BodyTuple != nil || fn.BodyReference.Valid() || len(p.Expressions) != 0 || len(report.Diagnostics) != 0 || !p.Valid() {
		t.Fatalf("decomposed inner slot accepted integer tuple export: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
}

func declarationByName(p IndexedProgram, name string) Declaration {
	for _, decl := range p.Declarations {
		if decl.Name == name {
			return decl
		}
	}
	return Declaration{}
}

func TestIdentifierLabeledNestedOnPositionalOuterIsNotLowered(t *testing.T) {
	const library = "left: 1\nright: 2\nthird: 3\n"
	for _, body := range []string{
		"{ (inner: (left: left, right: right), third: third) }",
		"{ return (inner: (left: left, right: right), third: third) }",
	} {
		t.Run(body, func(t *testing.T) {
			consumer := "Int: type ()\n(left, right, third) = import(\"lib\")\nuse = fn() ((Int, Int), Int) " + body + "\n"
			p, report := buildSelectiveFunctions(t, "lib", library, consumer)
			fn, ok := functionByName(p, "use")
			if !ok || fn.BodyTuple != nil || fn.BodyReference.Valid() || len(p.Expressions) != 0 {
				t.Fatalf("identifier-labeled nested body was lowered: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
			}
		})
	}
}

func TestIdentifierLabeledInnerOnPositionalOuterIsNotLowered(t *testing.T) {
	const library = "left: 1\nright: 2\nthird: 3\n"
	for _, body := range []string{
		"{ ((left: left, right: right), third) }",
		"{ return ((left: left, right: right), third) }",
	} {
		t.Run(body, func(t *testing.T) {
			consumer := "Int: type ()\n(left, right, third) = import(\"lib\")\nuse = fn() ((Int, Int), Int) " + body + "\n"
			p, report := buildSelectiveFunctions(t, "lib", library, consumer)
			fn, ok := functionByName(p, "use")
			if !ok || fn.BodyTuple != nil || fn.BodyReference.Valid() || len(p.Expressions) != 0 {
				t.Fatalf("identifier-labeled inner on positional outer was lowered: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
			}
		})
	}
}

func TestNumericOuterIdentifierInnerOnPositionalResultIsNotLowered(t *testing.T) {
	const library = "left: 1\nright: 2\nthird: 3\n"
	for _, body := range []string{
		"{ (1: third, 0: (left: left, right: right)) }",
		"{ return (1: third, 0: (left: left, right: right)) }",
	} {
		t.Run(body, func(t *testing.T) {
			consumer := "Int: type ()\n(left, right, third) = import(\"lib\")\nuse = fn() ((Int, Int), Int) " + body + "\n"
			p, report := buildSelectiveFunctions(t, "lib", library, consumer)
			fn, ok := functionByName(p, "use")
			if !ok || fn.BodyTuple != nil || fn.BodyReference.Valid() || len(p.Expressions) != 0 {
				t.Fatalf("numeric outer with identifier inner was lowered: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
			}
		})
	}
}

func TestPositionalNestedImportOnPositionalOuterMatchesLabeledNamed(t *testing.T) {
	const library = "left: 1\nright: 2\nthird: 3\n"
	const importLine = "Int: type ()\n(left, right, third) = import(\"lib\")\n"
	const namedSig = "(inner: (left: Int, right: Int), third: Int) "
	positional, reportPos := buildSelectiveFunctions(t, "lib", library, importLine+
		"pos = fn() ((Int, Int), Int) { ((left, right), third) }\n")
	named, reportNamed := buildSelectiveFunctions(t, "lib", library, importLine+
		"named = fn() "+namedSig+"{ (inner: (left: left, right: right), third: third) }\n")
	pos, posOK := functionByName(positional, "pos")
	namedFn, namedOK := functionByName(named, "named")
	if len(reportPos.Diagnostics) != 0 || len(reportNamed.Diagnostics) != 0 || !posOK || !namedOK || !positional.Valid() || !named.Valid() {
		t.Fatalf("build failed")
	}
	assertDecomposedNestedImportBody(t, positional, pos)
	assertDecomposedNestedImportBody(t, named, namedFn)
	compareDecomposedImportBodiesByName(t, positional, pos, named, namedFn)
}

func TestIdentifierLabeledNamedResultPermutedNestedBodyLowers(t *testing.T) {
	const library = "left: 1\nright: 2\nthird: 3\n"
	const consumer = "Int: type ()\n(left, right, third) = import(\"lib\")\n" +
		"use = fn() (inner: (left: Int, right: Int), third: Int) { (third: third, inner: (left: left, right: right)) }\n"
	p, report := buildSelectiveFunctions(t, "lib", library, consumer)
	fn, ok := functionByName(p, "use")
	if len(report.Diagnostics) != 0 || !ok || len(p.Expressions) != 3 || !p.Valid() {
		t.Fatalf("build failed: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
	if !slices.Equal(fn.BodyTuple.LogicalSlots, []uint32{1, 0}) {
		t.Fatalf("outer logical slots = %#v", fn.BodyTuple.LogicalSlots)
	}
	assertDecomposedNestedImportBody(t, p, fn)
}

func TestIdentifierLabeledNamedResultPermutedMatchesPositional(t *testing.T) {
	const library = "left: 1\nright: 2\nthird: 3\n"
	const importLine = "Int: type ()\n(left, right, third) = import(\"lib\")\n"
	const sig = "(inner: (left: Int, right: Int), third: Int) "
	positional, reportPos := buildSelectiveFunctions(t, "lib", library, importLine+
		"pos = fn() "+sig+"{ ((left, right), third) }\n")
	labeled, reportLab := buildSelectiveFunctions(t, "lib", library, importLine+
		"lab = fn() "+sig+"{ (third: third, inner: (left: left, right: right)) }\n")
	pos, posOK := functionByName(positional, "pos")
	lab, labOK := functionByName(labeled, "lab")
	if len(reportPos.Diagnostics) != 0 || len(reportLab.Diagnostics) != 0 || !posOK || !labOK || !positional.Valid() || !labeled.Valid() {
		t.Fatalf("build failed")
	}
	compareDecomposedImportBodiesByName(t, positional, pos, labeled, lab)
}

func TestIdentifierLabeledInnerPermutedNestedBodyLowers(t *testing.T) {
	const library = "left: 1\nright: 2\nthird: 3\n"
	const consumer = "Int: type ()\n(left, right, third) = import(\"lib\")\n" +
		"use = fn() (inner: (left: Int, right: Int), third: Int) { (inner: (right: right, left: left), third: third) }\n"
	p, report := buildSelectiveFunctions(t, "lib", library, consumer)
	fn, ok := functionByName(p, "use")
	if len(report.Diagnostics) != 0 || !ok || len(p.Expressions) != 3 || !p.Valid() {
		t.Fatalf("build failed: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
	inner := decomposedNestedInnerSlot(fn.BodyTuple)
	if inner == nil || !slices.Equal(inner.LogicalSlots, []uint32{1, 0}) {
		t.Fatalf("inner logical slots = %#v", inner)
	}
	assertDecomposedNestedImportBody(t, p, fn)
}

func TestIdentifierLabeledInnerPermutedMatchesPositional(t *testing.T) {
	const library = "left: 1\nright: 2\nthird: 3\n"
	const importLine = "Int: type ()\n(left, right, third) = import(\"lib\")\n"
	const sig = "(inner: (left: Int, right: Int), third: Int) "
	positional, reportPos := buildSelectiveFunctions(t, "lib", library, importLine+
		"pos = fn() "+sig+"{ ((left, right), third) }\n")
	labeled, reportLab := buildSelectiveFunctions(t, "lib", library, importLine+
		"lab = fn() "+sig+"{ (inner: (right: right, left: left), third: third) }\n")
	pos, posOK := functionByName(positional, "pos")
	lab, labOK := functionByName(labeled, "lab")
	if len(reportPos.Diagnostics) != 0 || len(reportLab.Diagnostics) != 0 || !posOK || !labOK || !positional.Valid() || !labeled.Valid() {
		t.Fatalf("build failed")
	}
	compareDecomposedImportBodiesByName(t, positional, pos, labeled, lab)
}

func TestIdentifierLabeledOuterAndInnerPermutedNestedBodyLowers(t *testing.T) {
	const library = "left: 1\nright: 2\nthird: 3\n"
	const consumer = "Int: type ()\n(left, right, third) = import(\"lib\")\n" +
		"use = fn() (inner: (left: Int, right: Int), third: Int) { (third: third, inner: (right: right, left: left)) }\n"
	p, report := buildSelectiveFunctions(t, "lib", library, consumer)
	fn, ok := functionByName(p, "use")
	if len(report.Diagnostics) != 0 || !ok || len(p.Expressions) != 3 || !p.Valid() {
		t.Fatalf("build failed: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
	if !slices.Equal(fn.BodyTuple.LogicalSlots, []uint32{1, 0}) {
		t.Fatalf("outer logical slots = %#v", fn.BodyTuple.LogicalSlots)
	}
	inner := decomposedNestedInnerSlot(fn.BodyTuple)
	if inner == nil || !slices.Equal(inner.LogicalSlots, []uint32{1, 0}) {
		t.Fatalf("inner logical slots = %#v", inner)
	}
	assertDecomposedNestedImportBody(t, p, fn)
}

func assertIdentifierLabeledNestedMixedLiteralImportBody(t *testing.T, p IndexedProgram, fn Function) {
	t.Helper()
	if !slices.Equal(fn.BodyTuple.LogicalSlots, []uint32{1, 0}) {
		t.Fatalf("outer logical slots = %#v", fn.BodyTuple.LogicalSlots)
	}
	assertMixedNestedLiteralImportBody(t, p, fn)
}

func TestIdentifierLabeledNestedMixedLiteralImportBodyLowers(t *testing.T) {
	const library = "right: 2\nthird: 3\n"
	const consumer = "Int = Word\n(right, third) = import(\"lib\")\n" +
		"use = fn() (inner: (left: Int, right: Int), third: Int) { (third: third, inner: (right: right, left: 1)) }\n"
	p, report := buildSelectiveWithLiteralDefaults(t, "lib", library, consumer)
	fn, ok := functionByName(p, "use")
	if len(report.Diagnostics) != 0 || !ok || len(p.Expressions) != 3 || !p.Valid() {
		t.Fatalf("build failed: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
	assertIdentifierLabeledNestedMixedLiteralImportBody(t, p, fn)
}

func TestIdentifierLabeledNestedMixedLiteralImportMatchesPositional(t *testing.T) {
	const library = "right: 2\nthird: 3\n"
	const importLine = "Int = Word\n(right, third) = import(\"lib\")\n"
	const sig = "(inner: (left: Int, right: Int), third: Int) "
	consumer := importLine +
		"pos = fn() " + sig + "{ ((1, right), third) }\n" +
		"lab = fn() " + sig + "{ (third: third, inner: (right: right, left: 1)) }\n"
	p, report := buildSelectiveWithLiteralDefaults(t, "lib", library, consumer)
	pos, posOK := functionByName(p, "pos")
	lab, labOK := functionByName(p, "lab")
	if len(report.Diagnostics) != 0 || !posOK || !labOK || !p.Valid() {
		t.Fatalf("build failed: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
	assertMixedNestedLiteralImportBody(t, p, pos)
	assertIdentifierLabeledNestedMixedLiteralImportBody(t, p, lab)
	compareMixedNestedBodyMembersAcross(t, p, pos, lab)
}

func TestIdentifierLabeledNestedMixedLiteralImportBodyAcceptsReturn(t *testing.T) {
	const library = "right: 2\nthird: 3\n"
	const importLine = "Int = Word\n(right, third) = import(\"lib\")\n"
	const sig = "(inner: (left: Int, right: Int), third: Int) "
	for _, body := range []string{
		"{ (third: third, inner: (right: right, left: 1)) }",
		"{ return (third: third, inner: (right: right, left: 1)) }",
	} {
		t.Run(body, func(t *testing.T) {
			consumer := importLine + "use = fn() " + sig + body + "\n"
			p, report := buildSelectiveWithLiteralDefaults(t, "lib", library, consumer)
			fn, ok := functionByName(p, "use")
			if len(report.Diagnostics) != 0 || !ok || !p.Valid() {
				t.Fatalf("build failed: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
			}
			assertIdentifierLabeledNestedMixedLiteralImportBody(t, p, fn)
		})
	}
}

func TestParsedIdentifierLabeledNestedMixedLiteralImportTupleBodyReference(t *testing.T) {
	const consumer = "Int = Word\n(right) = import(\"lib\")\n" +
		"use = fn() (inner: (left: Int, right: Int), third: Int) { (third: third, inner: (right: right, left: 1)) }\n"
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
		len(body.structured.members) != 2 || !slices.Equal(body.structured.memberLabels, []string{"third", "inner"}) ||
		body.structured.members[0].ref == nil || body.structured.members[0].ref.name != "third" ||
		body.structured.members[1].nested == nil {
		t.Fatalf("outer = %v %#v", ok, body.structured)
	}
	inner := body.structured.members[1].nested
	if !inner.identifierLabels || !slices.Equal(inner.memberLabels, []string{"right", "left"}) ||
		len(inner.members) != 2 || inner.members[0].ref == nil || inner.members[0].ref.name != "right" ||
		inner.members[1].literal == nil || inner.members[1].literal.text != "1" {
		t.Fatalf("inner = %#v", inner)
	}
}

func assertNumericNamedNestedMixedLiteralImportBody(t *testing.T, p IndexedProgram, fn Function) {
	t.Helper()
	if !slices.Equal(fn.BodyTuple.LogicalSlots, []uint32{1, 0}) {
		t.Fatalf("outer logical slots = %#v", fn.BodyTuple.LogicalSlots)
	}
	inner := decomposedNestedInnerSlot(fn.BodyTuple)
	if inner == nil || !slices.Equal(inner.LogicalSlots, []uint32{1, 0}) {
		t.Fatalf("inner logical slots = %#v", inner)
	}
	assertMixedNestedLiteralImportBody(t, p, fn)
}

func TestNumericNamedNestedMixedLiteralImportBodyLowers(t *testing.T) {
	const library = "right: 2\nthird: 3\n"
	const consumer = "Int = Word\n(right, third) = import(\"lib\")\n" +
		"use = fn() (inner: (left: Int, right: Int), third: Int) { (1: third, 0: (1: right, 0: 1)) }\n"
	p, report := buildSelectiveWithLiteralDefaults(t, "lib", library, consumer)
	fn, ok := functionByName(p, "use")
	if len(report.Diagnostics) != 0 || !ok || len(p.Expressions) != 3 || !p.Valid() {
		t.Fatalf("build failed: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
	assertNumericNamedNestedMixedLiteralImportBody(t, p, fn)
}

func TestNumericNamedNestedMixedLiteralImportMatchesPositional(t *testing.T) {
	const library = "right: 2\nthird: 3\n"
	const importLine = "Int = Word\n(right, third) = import(\"lib\")\n"
	const sig = "(inner: (left: Int, right: Int), third: Int) "
	consumer := importLine +
		"pos = fn() " + sig + "{ ((1, right), third) }\n" +
		"num = fn() " + sig + "{ (1: third, 0: (1: right, 0: 1)) }\n"
	p, report := buildSelectiveWithLiteralDefaults(t, "lib", library, consumer)
	pos, posOK := functionByName(p, "pos")
	num, numOK := functionByName(p, "num")
	if len(report.Diagnostics) != 0 || !posOK || !numOK || !p.Valid() {
		t.Fatalf("build failed: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
	}
	assertMixedNestedLiteralImportBody(t, p, pos)
	assertNumericNamedNestedMixedLiteralImportBody(t, p, num)
	compareMixedNestedBodyMembersAcross(t, p, pos, num)
}

func TestNumericNamedNestedMixedLiteralImportBodyAcceptsReturn(t *testing.T) {
	const library = "right: 2\nthird: 3\n"
	const importLine = "Int = Word\n(right, third) = import(\"lib\")\n"
	const sig = "(inner: (left: Int, right: Int), third: Int) "
	for _, body := range []string{
		"{ (1: third, 0: (1: right, 0: 1)) }",
		"{ return (1: third, 0: (1: right, 0: 1)) }",
	} {
		t.Run(body, func(t *testing.T) {
			consumer := importLine + "use = fn() " + sig + body + "\n"
			p, report := buildSelectiveWithLiteralDefaults(t, "lib", library, consumer)
			fn, ok := functionByName(p, "use")
			if len(report.Diagnostics) != 0 || !ok || !p.Valid() {
				t.Fatalf("build failed: diagnostics=%+v\n%s", report.Diagnostics, p.Dump())
			}
			assertNumericNamedNestedMixedLiteralImportBody(t, p, fn)
		})
	}
}

func TestParsedNumericNamedNestedMixedLiteralImportTupleBodyReference(t *testing.T) {
	const consumer = "Int = Word\n(right) = import(\"lib\")\n" +
		"use = fn() (inner: (left: Int, right: Int), third: Int) { (1: third, 0: (1: right, 0: 1)) }\n"
	src := source.NewSource([]byte(consumer), "main.tup")
	module, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	fn := module.TopLevelItems[2].(*ast.FunctionDeclaration)
	files := SourceFileTable{{ID: 2, Path: "main.tup", Module: ModuleFileName{ModuleName: "main"}}}
	owner := parsedFunctionOriginNode(fn, files)
	body, ok := parsedPositionalTupleBodyReference(fn, owner, files)
	if !ok || body.structured == nil || len(body.structured.members) != 2 {
		t.Fatalf("parse = %v %#v", ok, body)
	}
	if body.structured.members[0].ref == nil || body.structured.members[0].ref.name != "third" ||
		body.structured.members[1].nested == nil || !slices.Equal(body.structured.logicalSlots, []uint32{1, 0}) {
		t.Fatalf("outer = %#v", body.structured)
	}
	inner := body.structured.members[1].nested
	if len(inner.members) != 2 || inner.members[0].ref == nil || inner.members[0].ref.name != "right" ||
		inner.members[1].literal == nil || inner.members[1].literal.text != "1" ||
		!slices.Equal(inner.logicalSlots, []uint32{1, 0}) {
		t.Fatalf("inner = %#v", inner)
	}
}

func TestParsedIdentifierLabeledNestedTupleBodyReference(t *testing.T) {
	const consumer = "Int: type ()\n(left, right, third) = import(\"lib\")\n" +
		"use = fn() ((Int, Int), Int) { (inner: (left: left, right: right), third: third) }\n"
	src := source.NewSource([]byte(consumer), "main.tup")
	module, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	fn := module.TopLevelItems[2].(*ast.FunctionDeclaration)
	files := SourceFileTable{{ID: 2, Path: "main.tup", Module: ModuleFileName{ModuleName: "main"}}}
	owner := parsedFunctionOriginNode(fn, files)
	body, ok := parsedStructuredPositionalTupleBodyReference(fn, owner, files)
	if !ok || body.structured == nil || len(body.structured.members) != 2 ||
		!body.structured.identifierLabels || body.structured.numericLabels {
		t.Fatalf("parse = %v %#v", ok, body.structured)
	}
	if !slices.Equal(body.structured.memberLabels, []string{"inner", "third"}) ||
		body.structured.members[0].nested == nil || body.structured.members[1].ref == nil ||
		body.structured.members[1].ref.name != "third" {
		t.Fatalf("structured = %#v", body.structured)
	}
	inner := body.structured.members[0].nested
	if !inner.identifierLabels || !slices.Equal(inner.memberLabels, []string{"left", "right"}) ||
		len(inner.members) != 2 || inner.members[0].ref == nil || inner.members[1].ref == nil {
		t.Fatalf("inner = %#v", inner)
	}
}

func TestParsedNestedImportStructuredTupleBodyReference(t *testing.T) {
	const consumer = "Int: type ()\n(left, right, third) = import(\"lib\")\n" +
		"use = fn() ((Int, Int), Int) { ((left, right), third) }\n"
	src := source.NewSource([]byte(consumer), "main.tup")
	module, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	fn := module.TopLevelItems[2].(*ast.FunctionDeclaration)
	files := SourceFileTable{{ID: 2, Path: "main.tup", Module: ModuleFileName{ModuleName: "main"}}}
	owner := parsedFunctionOriginNode(fn, files)
	body, ok := parsedPositionalTupleBodyReference(fn, owner, files)
	if !ok || body.structured == nil || len(body.structured.members) != 2 || body.structured.members[0].nested == nil || body.structured.members[1].ref == nil {
		t.Fatalf("parse = %v %#v", ok, body)
	}
	inner := body.structured.members[0].nested
	if len(inner.members) != 2 || inner.members[0].ref == nil || inner.members[1].ref == nil {
		t.Fatalf("inner = %#v", inner)
	}
}

func TestParsedStructuredTupleBodyReference(t *testing.T) {
	src := source.NewSource([]byte("Int: type ()\nwrap = fn() ((Int, Int), Int) { ((1, 2), 3) }\n"), "main.tup")
	module, err := parse.Module(src, ast.NewModule("main"))
	if err != nil {
		t.Fatal(err)
	}
	fn := module.TopLevelItems[1].(*ast.FunctionDeclaration)
	files := SourceFileTable{{ID: 1, Path: "main.tup", Module: ModuleFileName{ModuleName: "main"}}}
	owner := parsedFunctionOriginNode(fn, files)
	body, ok := parsedStructuredPositionalTupleBodyReference(fn, owner, files)
	if !ok || body.structured == nil || len(body.structured.members) != 2 {
		t.Fatalf("parse = %v %#v owner=%#v", ok, body, owner)
	}
}
