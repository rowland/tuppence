package ir

import (
	"slices"
	"testing"

	"github.com/rowland/tuppence/tup/ast"
	"github.com/rowland/tuppence/tup/parse"
	"github.com/rowland/tuppence/tup/tok"
)

func TestExistingSelectorsCommitOnlyWithBatch(t *testing.T) {
	p, report := compileNestedLiteralMain(t, "one = fn(x: Word) Word { x }\n")
	if len(report.Diagnostics) != 0 {
		t.Fatal(report.Formatted)
	}
	for i, f := range p.Functions {
		d, _ := p.Declarations.Find(f.Declaration)
		if d.Name != "one" {
			continue
		}
		p.Functions[i].OverloadSelectors = nil
		tokens, err := tok.Tokenize([]byte("other = fn(x: Word) Word { x }"), "main.tup")
		if err != nil {
			t.Fatal(err)
		}
		decl, rest, err := parse.FunctionDeclaration(tokens)
		if err != nil || len(rest) != 1 {
			t.Fatal(rest, err)
		}
		mod := ast.NewModule("main")
		mod.AddTopLevelItem(decl)
		scope, _ := p.Scopes.Find(d.Scope)
		old := p.Functions
		if ok, _ := CompileParsedModuleFunctionDeclarations(&p, mod, scope.Module, d.Scope, p.SourceFiles, p.Declarations[0].ID); ok || old[i].OverloadSelectors != nil {
			t.Fatal("rejected batch edited old selector")
		}
		if ok, ds := CompileParsedModuleFunctionDeclarations(&p, mod, scope.Module, d.Scope, p.SourceFiles, nextDeclarationID(p.Declarations)); !ok || !slices.Equal(p.Functions[i].OverloadSelectors, canonicalOverloadSelectors(f)) || old[i].OverloadSelectors != nil {
			t.Fatal("selector publication", ds)
		}
		return
	}
	t.Fatal("missing function")
}

func TestCanonicalOverloadSelectorsReturnFirst(t *testing.T) {
	fn := Function{
		Result:     TypeID(1),
		Parameters: []FunctionParameter{{Type: TypeID(2)}, {Type: TypeID(3)}},
	}
	got := canonicalOverloadSelectors(fn)
	want := []TypeID{1, 2, 3}
	if !slices.Equal(got, want) {
		t.Fatalf("selectors = %v want %v", got, want)
	}
}

func TestCallOverloadSelectorPrefixFiltersCandidates(t *testing.T) {
	program := IndexedProgram{
		Scopes: ScopeTable{{ID: ScopeID(1), Module: ModuleID(1), Kind: ScopeModule, Origin: testOrigin()}},
		Declarations: DeclarationTable{
			{ID: DeclID(1), Scope: ScopeID(1), Name: "parse", Kind: DeclFunction, Origin: testOrigin()},
			{ID: DeclID(2), Scope: ScopeID(1), Name: "parse", Kind: DeclFunction, Origin: testOrigin()},
		},
		Functions: FunctionTable{
			{ID: FunctionID(10), Declaration: DeclID(1), Parameters: []FunctionParameter{{Type: TypeID(20)}}, Result: TypeID(100), Effect: EffectPure, OverloadSelectors: []TypeID{100, 20}, Origin: testOrigin()},
			{ID: FunctionID(11), Declaration: DeclID(2), Parameters: []FunctionParameter{{Type: TypeID(20)}}, Result: TypeID(101), Effect: EffectPure, OverloadSelectors: []TypeID{101, 20}, Origin: testOrigin()},
		},
	}
	call := CallExpr{ID: 1, Scope: ScopeID(1), Name: "parse", Origin: testOrigin(), Arguments: []CallArgument{{Type: TypeID(20)}}}
	if got := program.FindCallCandidates(call); len(got) != 2 {
		t.Fatalf("expected both overloads without call selectors, got %v", got)
	}
	call.SelectorTypes = []TypeID{101}
	if got := program.FindCallCandidates(call); len(got) != 1 || got[0] != FunctionID(11) {
		t.Fatalf("expected float overload, got %v", got)
	}
}

func TestDeclaredReturnOverloadStoresCanonicalSelectors(t *testing.T) {
	const src = `Int = Word
String = Text
Text = type(value: String)
Point = type(x: Int, y: Int)
Point.new[Point, String] = fn(a: String, b: String) Point { Point.new(Int.new(a), Int.new(b)) }
ints = fn() Point { (1, 2) }
`
	p, report := compileNestedLiteralMain(t, src)
	if len(report.Diagnostics) != 0 || !p.Valid() {
		t.Fatalf("build failed: %+v\n%s", report.Diagnostics, p.Dump())
	}
	var userNew, generatedNew Function
	for _, fn := range p.Functions {
		decl, ok := p.Declarations.Find(fn.Declaration)
		if !ok || decl.Name != "new" || !decl.OwnerType.Valid() {
			continue
		}
		if fn.GeneratedConstructor {
			generatedNew = fn
		} else {
			userNew = fn
		}
	}
	wantUser := append([]TypeID{userNew.Result}, userNew.Parameters[0].Type, userNew.Parameters[1].Type)
	wantGenerated := append([]TypeID{generatedNew.Result}, generatedNew.Parameters[0].Type, generatedNew.Parameters[1].Type)
	if !slices.Equal(userNew.OverloadSelectors, wantUser) {
		t.Fatalf("user canonical selectors = %v want %v", userNew.OverloadSelectors, wantUser)
	}
	if !slices.Equal(generatedNew.OverloadSelectors, wantGenerated) {
		t.Fatalf("generated canonical selectors = %v want %v", generatedNew.OverloadSelectors, wantGenerated)
	}
}

func TestCallSiteASTSelectorsDisambiguateNumberFromString(t *testing.T) {
	scope := ScopeID(1)
	origin := testOrigin()
	p := IndexedProgram{
		PrimaryModule: ModuleID(1),
		Modules:       ModuleTable{{ID: ModuleID(1), Name: "main", Path: "main", Files: []FileID{1}, Origin: origin}},
		SourceFiles:   SourceFileTable{{ID: FileID(1), Path: "main.tup", Module: ModuleFileName{ModuleName: "main"}}},
		Scopes:        ScopeTable{{ID: scope, Module: ModuleID(1), Kind: ScopeModule, Origin: origin}},
		Declarations: DeclarationTable{
			{ID: DeclID(1), Scope: scope, Name: "Count", Kind: DeclType, Origin: origin},
			{ID: DeclID(2), Scope: scope, Name: "Tag", Kind: DeclType, Origin: origin},
			{ID: DeclID(3), Scope: scope, Name: "number_from_string", Kind: DeclFunction, Origin: origin},
			{ID: DeclID(4), Scope: scope, Name: "number_from_string", Kind: DeclFunction, Origin: origin},
		},
		Types: TypeTable{
			{ID: TypeID(100), Name: "Count", Kind: TypeNominal, Declaration: DeclID(1), HomeModule: ModuleID(1), Origin: origin},
			{ID: TypeID(101), Name: "Tag", Kind: TypeNominal, Declaration: DeclID(2), HomeModule: ModuleID(1), Origin: origin},
			{ID: TypeID(102), Name: "String", Kind: TypeNominal, Declaration: DeclID(5), HomeModule: ModuleID(1), Origin: origin},
		},
		Functions: FunctionTable{
			{ID: FunctionID(10), Declaration: DeclID(3), Parameters: []FunctionParameter{{Type: TypeID(102)}}, Result: TypeID(100), Effect: EffectPure, OverloadSelectors: []TypeID{100, 102}, Origin: origin},
			{ID: FunctionID(11), Declaration: DeclID(4), Parameters: []FunctionParameter{{Type: TypeID(102)}}, Result: TypeID(101), Effect: EffectPure, OverloadSelectors: []TypeID{101, 102}, Origin: origin},
		},
	}
	tokens, err := tok.Tokenize([]byte(`number_from_string[Count]("123")`), "main.tup")
	if err != nil {
		t.Fatal(err)
	}
	fc, rest, err := parse.FunctionCall(tokens)
	if err != nil || len(rest) != 1 || rest[0].Type != tok.TokEOF {
		t.Fatalf("parse call: %v rest=%v", err, rest)
	}
	selectors, diagnostic := p.overloadSelectorsForASTCall(scope, fc, p.SourceFiles)
	if diagnostic != nil {
		t.Fatalf("selectors: %+v", diagnostic)
	}
	if len(selectors) != 1 || selectors[0] != TypeID(100) {
		t.Fatalf("selectors = %v want [100]", selectors)
	}
	call := CallExpr{ID: 1, Scope: scope, Name: "number_from_string", Origin: origin,
		Arguments: []CallArgument{{Type: TypeID(102)}}, SelectorTypes: selectors}
	if got := p.FindCallCandidates(call); len(got) != 1 || got[0] != FunctionID(10) {
		t.Fatalf("Count overload = %v", got)
	}
	call.SelectorTypes = []TypeID{101}
	if got := p.FindCallCandidates(call); len(got) != 1 || got[0] != FunctionID(11) {
		t.Fatalf("Tag overload = %v", got)
	}
}

func TestOverloadCallAmbiguousDiagnostic(t *testing.T) {
	scope := ScopeID(1)
	origin := testOrigin()
	p := IndexedProgram{
		Scopes: ScopeTable{{ID: scope, Module: ModuleID(1), Kind: ScopeModule, Origin: origin}},
		Declarations: DeclarationTable{
			{ID: DeclID(1), Scope: scope, Name: "pick", Kind: DeclFunction, Origin: origin},
			{ID: DeclID(2), Scope: scope, Name: "pick", Kind: DeclFunction, Origin: origin},
		},
		Functions: FunctionTable{
			{ID: FunctionID(10), Declaration: DeclID(1), Result: TypeID(100), Effect: EffectPure, OverloadSelectors: []TypeID{100}, Origin: origin},
			{ID: FunctionID(11), Declaration: DeclID(2), Result: TypeID(101), Effect: EffectPure, OverloadSelectors: []TypeID{101}, Origin: origin},
		},
	}
	call := CallExpr{ID: 1, Scope: scope, Name: "pick", Origin: origin}
	got := p.FindCallCandidatesWithResolution(call)
	if len(got.Functions) != 2 {
		t.Fatalf("expected two candidates, got %v", got.Functions)
	}
	if got.OverloadAmbiguity == nil || got.OverloadAmbiguity.Code != "OVERLOAD_CALL_AMBIGUOUS" {
		t.Fatalf("expected ambiguity diagnostic, got %+v", got.OverloadAmbiguity)
	}
}

func TestCallSiteQualifiedSelectorResolvesToTypeID(t *testing.T) {
	scope := ScopeID(1)
	origin := testOrigin()
	libModule := ModuleID(2)
	countDecl := DeclID(10)
	countType := TypeID(100)
	p := IndexedProgram{
		PrimaryModule: ModuleID(1),
		Modules: ModuleTable{
			{ID: ModuleID(1), Name: "main", Path: "main", Files: []FileID{1},
				Imports: []ImportBinding{{LocalName: "t", Path: "lib", Target: libModule, Origin: origin}}, Origin: origin},
			{ID: libModule, Name: "lib", Path: "lib", Files: []FileID{2}, Origin: origin},
		},
		SourceFiles: SourceFileTable{
			{ID: FileID(1), Path: "main.tup", Module: ModuleFileName{ModuleName: "main"}},
		},
		Scopes: ScopeTable{
			{ID: scope, Module: ModuleID(1), Kind: ScopeModule, Origin: origin},
			{ID: ScopeID(2), Module: libModule, Kind: ScopeModule, Origin: origin},
		},
		Declarations: DeclarationTable{
			{ID: countDecl, Scope: ScopeID(2), Name: "Count", Kind: DeclType, Exported: true, Origin: origin},
			{ID: DeclID(3), Scope: scope, Name: "parse", Kind: DeclFunction, Origin: origin},
			{ID: DeclID(4), Scope: scope, Name: "parse", Kind: DeclFunction, Origin: origin},
		},
		Types: TypeTable{
			{ID: countType, Name: "Count", Kind: TypeNominal, Declaration: countDecl, HomeModule: libModule, Origin: origin},
			{ID: TypeID(101), Name: "Tag", Kind: TypeNominal, Declaration: DeclID(11), HomeModule: ModuleID(1), Origin: origin},
			{ID: TypeID(102), Name: "String", Kind: TypeNominal, Declaration: DeclID(12), HomeModule: ModuleID(1), Origin: origin},
		},
		Functions: FunctionTable{
			{ID: FunctionID(10), Declaration: DeclID(3), Parameters: []FunctionParameter{{Type: TypeID(102)}}, Result: countType, Effect: EffectPure, OverloadSelectors: []TypeID{countType, 102}, Origin: origin},
			{ID: FunctionID(11), Declaration: DeclID(4), Parameters: []FunctionParameter{{Type: TypeID(102)}}, Result: TypeID(101), Effect: EffectPure, OverloadSelectors: []TypeID{101, 102}, Origin: origin},
		},
	}
	qualRef := ast.NewTypeReference(
		[]*ast.Identifier{ast.NewIdentifier("t", nil, 0, 1)},
		ast.NewTypeIdentifier("Count", nil, 2, 5),
		nil, 0, 7,
	)
	fc := ast.NewFunctionCall(
		ast.NewIdentifier("parse", nil, 0, 5),
		ast.NewFunctionParameterTypes([]ast.FunctionParameterType{qualRef}),
		nil, nil,
	)
	selectors, diagnostic := p.overloadSelectorsForASTCall(scope, fc, p.SourceFiles)
	if diagnostic != nil {
		t.Fatalf("selectors: %+v", diagnostic)
	}
	if len(selectors) != 1 || selectors[0] != countType {
		t.Fatalf("selectors = %v want [%d]", selectors, countType)
	}
	if !selectors[0].Valid() {
		t.Fatalf("selector must be a valid TypeID, got %v", selectors[0])
	}
	call := CallExpr{ID: 1, Scope: scope, Name: "parse", Origin: origin,
		Arguments: []CallArgument{{Type: TypeID(102)}}, SelectorTypes: selectors}
	if got := p.FindCallCandidates(call); len(got) != 1 || got[0] != FunctionID(10) {
		t.Fatalf("lib.Count overload = %v", got)
	}
}

func TestTypeConstructorCallSiteSelectorsResolveToTypeID(t *testing.T) {
	scope := ScopeID(1)
	origin := testOrigin()
	countType := TypeID(100)
	p := IndexedProgram{
		Scopes:       ScopeTable{{ID: scope, Module: ModuleID(1), Kind: ScopeModule, Origin: origin}},
		Declarations: DeclarationTable{{ID: DeclID(1), Scope: scope, Name: "Count", Kind: DeclType, Origin: origin}},
		Types:        TypeTable{{ID: countType, Name: "Count", Kind: TypeNominal, Declaration: DeclID(1), HomeModule: ModuleID(1), Origin: origin}},
		SourceFiles:  SourceFileTable{{ID: FileID(1), Path: "main.tup", Module: ModuleFileName{ModuleName: "main"}}},
	}
	tokens, err := tok.Tokenize([]byte(`Count[Count]()`), "main.tup")
	if err != nil {
		t.Fatal(err)
	}
	ctor, rest, err := parse.TypeConstructorCall(tokens)
	if err != nil || len(rest) != 1 || rest[0].Type != tok.TokEOF {
		t.Fatalf("parse ctor: %v rest=%v", err, rest)
	}
	selectors, diagnostic := p.overloadSelectorsForASTTypeConstructor(scope, ctor, p.SourceFiles)
	if diagnostic != nil {
		t.Fatalf("selectors: %+v", diagnostic)
	}
	if len(selectors) != 1 || selectors[0] != countType {
		t.Fatalf("selectors = %v want [%d]", selectors, countType)
	}
}

func TestParsedFunctionBodyRecordsOverloadBracketCalls(t *testing.T) {
	const src = `Int = Word
String = Text
Text = type(value: String)
Count = type(value: Int)
Tag = type(value: Int)
number_from_string[Count] = fn(s: String) Count { Count.new(0) }
number_from_string[Tag] = fn(s: String) Tag { Tag.new(0) }
pick_count = fn() Count { number_from_string[Count]("1") }
`
	p, report := compileNestedLiteralMain(t, src)
	if len(report.Diagnostics) != 0 {
		t.Fatalf("build diagnostics: %+v", report.Diagnostics)
	}
	var countType TypeID
	for _, fn := range p.Functions {
		decl, ok := p.Declarations.Find(fn.Declaration)
		if !ok || decl.Name != "number_from_string" || len(fn.OverloadSelectors) == 0 {
			continue
		}
		if fn.Result.Valid() && fn.OverloadSelectors[0] == fn.Result {
			countType = fn.Result
			break
		}
	}
	if !countType.Valid() {
		t.Fatalf("Count overload missing; calls=%d", len(p.Calls))
	}
	var bracketCall *CallExpr
	for i := range p.Calls {
		c := &p.Calls[i]
		if c.Name == "number_from_string" && len(c.SelectorTypes) > 0 {
			bracketCall = c
			break
		}
	}
	if bracketCall == nil {
		t.Fatalf("expected bracketed call in Calls, got %d calls", len(p.Calls))
	}
	if len(bracketCall.SelectorTypes) != 1 || bracketCall.SelectorTypes[0] != countType {
		t.Fatalf("SelectorTypes = %v want [%d]", bracketCall.SelectorTypes, countType)
	}
	if len(bracketCall.Arguments) != 1 || bracketCall.Arguments[0].Literal != LiteralString || !bracketCall.Arguments[0].LiteralTemplate {
		t.Fatalf("Arguments = %+v want one string template literal", bracketCall.Arguments)
	}
	if !bracketCall.Valid() {
		t.Fatalf("bracket call invalid: %+v", bracketCall)
	}
	result := p.FindCallCandidatesWithResolution(*bracketCall)
	if result.OverloadAmbiguity != nil {
		t.Fatalf("unexpected ambiguity: %+v", result.OverloadAmbiguity)
	}
	if len(result.Functions) != 1 {
		t.Fatalf("expected one candidate, got %v", result.Functions)
	}
}

func TestParsedOverloadBracketCallLowersIdentifierAndTypeAnnotationArgs(t *testing.T) {
	const src = `Int = Word
String = Text
Text = type(value: String)
Count = type(value: Int)
Tag = type(value: Int)
number_from_string[Count] = fn(s: String) Count { Count.new(0) }
number_from_string[Tag] = fn(s: String) Tag { Tag.new(0) }
via_param = fn(s: String) Count { number_from_string[Count](s) }
via_annot = fn(s: String) Count { number_from_string[Count](s is String) }
`

	p, report := compileNestedLiteralMain(t, src)
	if len(report.Diagnostics) != 0 {
		t.Fatalf("build diagnostics: %+v", report.Diagnostics)
	}
	var stringType TypeID
	for _, fn := range p.Functions {
		decl, ok := p.Declarations.Find(fn.Declaration)
		if !ok || decl.Name != "number_from_string" || len(fn.Parameters) != 1 {
			continue
		}
		if fn.OverloadSelectors != nil && len(fn.OverloadSelectors) > 0 && fn.OverloadSelectors[0] == fn.Result {
			stringType = fn.Parameters[0].Type
			break
		}
	}
	if !stringType.Valid() {
		t.Fatalf("missing String parameter type on Count overload")
	}

	var paramCall, annotCall *CallExpr
	for i := range p.Calls {
		c := &p.Calls[i]
		if c.Name != "number_from_string" || len(c.SelectorTypes) == 0 {
			continue
		}
		if len(c.Arguments) != 1 || !c.Arguments[0].Type.Valid() || c.Arguments[0].Literal.Valid() {
			continue
		}
		if paramCall == nil {
			paramCall = c
			continue
		}
		annotCall = c
	}
	if paramCall == nil || annotCall == nil {
		t.Fatalf("expected two typed bracket calls, got %d calls: %+v", len(p.Calls), p.Calls)
	}
	for _, call := range []*CallExpr{paramCall, annotCall} {
		if call.Arguments[0].Type != stringType {
			t.Fatalf("argument type = %d want %d in %+v", call.Arguments[0].Type, stringType, call)
		}
		if !call.Valid() {
			t.Fatalf("call invalid: %+v", call)
		}
		result := p.FindCallCandidatesWithResolution(*call)
		if result.OverloadAmbiguity != nil || len(result.Functions) != 1 {
			t.Fatalf("resolution failed: %+v", result)
		}
	}
}
