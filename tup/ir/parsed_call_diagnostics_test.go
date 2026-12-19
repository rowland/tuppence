package ir

import (
	"slices"
	"testing"
)

func diagnosticCodes(report DiagnosticReport) []string {
	codes := make([]string, 0, len(report.Diagnostics))
	for _, d := range report.Diagnostics {
		codes = append(codes, d.Code)
	}
	return codes
}

func TestParsedOverloadBracketCallUnsupportedArgsDiagnostic(t *testing.T) {
	const src = `Int = Word
String = Text
Text = type(value: String)
Count = type(value: Int)
Tag = type(value: Int)
number_from_string[Count] = fn(s: String) Count { Count.new(0) }
number_from_string[Tag] = fn(s: String) Tag { Tag.new(0) }
bad = fn() Count { number_from_string[Count](1 ?/ 2) }
`
	p, report := compileNestedLiteralMain(t, src)
	if !slices.Contains(diagnosticCodes(report), "OVERLOAD_CALL_ARGS_UNSUPPORTED") {
		t.Fatalf("expected OVERLOAD_CALL_ARGS_UNSUPPORTED, diagnostics=%+v calls=%d", report.Diagnostics, len(p.Calls))
	}
	for _, call := range p.Calls {
		if call.Name == "number_from_string" && len(call.SelectorTypes) > 0 {
			t.Fatalf("unsupported bracket call should not be recorded: %+v", call)
		}
	}
}

func TestParsedOverloadBracketCallUnresolvedSelectorDiagnostic(t *testing.T) {
	const src = `Int = Word
String = Text
Text = type(value: String)
Count = type(value: Int)
Tag = type(value: Int)
Other = type(value: Int)
number_from_string[Count] = fn(s: String) Count { Count.new(0) }
number_from_string[Tag] = fn(s: String) Tag { Tag.new(0) }
bad = fn() Count { number_from_string[Other]("1") }
`
	p, report := compileNestedLiteralMain(t, src)
	if !slices.Contains(diagnosticCodes(report), "OVERLOAD_CALL_UNRESOLVED") {
		t.Fatalf("expected OVERLOAD_CALL_UNRESOLVED, diagnostics=%+v calls=%+v", report.Diagnostics, p.Calls)
	}
}

func TestAppendRecordedCallOverloadDiagnosticsUnresolved(t *testing.T) {
	scope := ScopeID(1)
	origin := testOrigin()
	p := &IndexedProgram{
		Scopes: ScopeTable{{ID: scope, Module: ModuleID(1), Kind: ScopeModule, Origin: origin}},
		Declarations: DeclarationTable{
			{ID: DeclID(1), Scope: scope, Name: "pick", Kind: DeclFunction, Origin: origin},
			{ID: DeclID(2), Scope: scope, Name: "pick", Kind: DeclFunction, Origin: origin},
		},
		Functions: FunctionTable{
			{ID: FunctionID(10), Declaration: DeclID(1), Result: TypeID(100), Effect: EffectPure, OverloadSelectors: []TypeID{100}, Origin: origin},
			{ID: FunctionID(11), Declaration: DeclID(2), Result: TypeID(101), Effect: EffectPure, OverloadSelectors: []TypeID{101}, Origin: origin},
		},
		Calls: []CallExpr{{
			ID: 1, Scope: scope, Name: "pick", Origin: origin,
			SelectorTypes: []TypeID{200},
		}},
	}
	p.appendRecordedCallOverloadDiagnostics(nil)
	var found bool
	for _, d := range p.Diagnostics {
		if d.Code == "OVERLOAD_CALL_UNRESOLVED" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected OVERLOAD_CALL_UNRESOLVED, got %+v", p.Diagnostics)
	}
}

func TestParsedOverloadBracketCallInNestedLocalFunction(t *testing.T) {
	const src = `Int = Word
String = Text
Text = type(value: String)
Count = type(value: Int)
Tag = type(value: Int)
number_from_string[Count] = fn(s: String) Count { Count.new(0) }
number_from_string[Tag] = fn(s: String) Tag { Tag.new(0) }
outer = fn(s: String) Count {
    inner = fn() Count { number_from_string[Count](s) }
    inner()
}
`

	p, report := compileNestedLiteralMain(t, src)
	if len(report.Diagnostics) != 0 {
		t.Fatalf("build diagnostics: %+v", report.Diagnostics)
	}
	rootScope := ScopeID(p.PrimaryModule)
	var nestedCall *CallExpr
	for i := range p.Calls {
		c := &p.Calls[i]
		if c.Name != "number_from_string" || len(c.SelectorTypes) == 0 {
			continue
		}
		if c.Scope == rootScope {
			continue
		}
		nestedCall = c
		break
	}
	if nestedCall == nil {
		t.Fatalf("expected bracket call from nested local body, calls=%+v", p.Calls)
	}
	result := p.FindCallCandidatesWithResolution(*nestedCall)
	if result.OverloadAmbiguity != nil || len(result.Functions) != 1 {
		t.Fatalf("nested call resolution failed: %+v", result)
	}
}

func TestParsedPlainCallRecordsAndResolves(t *testing.T) {
	const src = `Int = Word
String = Text
Text = type(value: String)
Count = type(value: Int)
identity = fn(x: Count) Count { x }
use = fn(n: Count) Count { identity(n) }
`

	p, report := compileNestedLiteralMain(t, src)
	if len(report.Diagnostics) != 0 {
		t.Fatalf("build diagnostics: %+v", report.Diagnostics)
	}
	var plain *CallExpr
	for i := range p.Calls {
		c := &p.Calls[i]
		if c.Name == "identity" && len(c.SelectorTypes) == 0 {
			plain = c
			break
		}
	}
	if plain == nil {
		t.Fatalf("expected plain identity call, calls=%+v", p.Calls)
	}
	result := p.FindCallCandidatesWithResolution(*plain)
	if result.OverloadAmbiguity != nil || len(result.Functions) != 1 {
		t.Fatalf("plain call resolution failed: %+v", result)
	}
}

func TestParsedPlainTypeOwnerScopedCallRecords(t *testing.T) {
	const src = `Int = Word
String = Text
Text = type(value: String)
Count = type(value: Int)
maker = fn() Count { Count.new(0) }
`

	p, report := compileNestedLiteralMain(t, src)
	if len(report.Diagnostics) != 0 {
		t.Fatalf("build diagnostics: %+v", report.Diagnostics)
	}
	var ownerScoped *CallExpr
	for i := range p.Calls {
		c := &p.Calls[i]
		if c.Qualifier == "Count" && c.Name == "new" && len(c.SelectorTypes) == 0 {
			ownerScoped = c
			break
		}
	}
	if ownerScoped == nil {
		t.Fatalf("expected type-owner Count.new in Calls, got %+v", p.Calls)
	}
	result := p.FindCallCandidatesWithResolution(*ownerScoped)
	if result.OverloadAmbiguity != nil || len(result.Functions) != 1 {
		t.Fatalf("type-owner call resolution failed: %+v", result)
	}
}

func TestParsedPlainTypeOwnerScopedCallInOverloadBodyRecords(t *testing.T) {
	const src = `Int = Word
String = Text
Text = type(value: String)
Count = type(value: Int)
number_from_string[Count] = fn(s: String) Count { Count.new(0) }
`

	p, report := compileNestedLiteralMain(t, src)
	if len(report.Diagnostics) != 0 {
		t.Fatalf("build diagnostics: %+v", report.Diagnostics)
	}
	var ownerScoped int
	for _, c := range p.Calls {
		if c.Qualifier == "Count" && c.Name == "new" {
			ownerScoped++
		}
	}
	if ownerScoped != 1 {
		t.Fatalf("expected one type-owner Count.new from overload body, got %d calls=%+v", ownerScoped, p.Calls)
	}
}

func TestParsedPlainNestedCallArgumentsRecordOuterSite(t *testing.T) {
	const src = `Int = Word
String = Text
Text = type(value: String)
Point = type(x: Int, y: Int)
Point.new[Point, String] = fn(a: String, b: String) Point { Point.new(Int.new(a), Int.new(b)) }
`

	p, report := compileNestedLiteralMain(t, src)
	if len(report.Diagnostics) != 0 || !p.Valid() {
		t.Fatalf("build failed: %+v\n%s", report.Diagnostics, p.Dump())
	}
	var plainPointNew int
	var intNew int
	for _, c := range p.Calls {
		if c.Qualifier == "Point" && c.Name == "new" && len(c.SelectorTypes) == 0 {
			plainPointNew++
		}
		if c.Qualifier == "Int" && c.Name == "new" && len(c.SelectorTypes) == 0 {
			intNew++
		}
	}
	if plainPointNew != 1 {
		t.Fatalf("expected one plain Point.new in overload body, got %d calls=%+v", plainPointNew, p.Calls)
	}
	if intNew != 2 {
		t.Fatalf("expected two Int.new nested calls, got %d calls=%+v", intNew, p.Calls)
	}
}

func TestParsedPlainCallUnsupportedArgsDiagnostic(t *testing.T) {
	const src = `Int = Word
String = Text
Text = type(value: String)
Count = type(value: Int)
identity = fn(x: Count) Count { x }
bad = fn() Count { identity(1 ?/ 2) }
`

	p, report := compileNestedLiteralMain(t, src)
	if !slices.Contains(diagnosticCodes(report), "PARSED_CALL_ARGS_UNSUPPORTED") {
		t.Fatalf("expected PARSED_CALL_ARGS_UNSUPPORTED, diagnostics=%+v calls=%d", report.Diagnostics, len(p.Calls))
	}
	for _, call := range p.Calls {
		if call.Name == "identity" && len(call.SelectorTypes) == 0 {
			t.Fatalf("unsupported plain call should not be recorded: %+v", call)
		}
	}
}
