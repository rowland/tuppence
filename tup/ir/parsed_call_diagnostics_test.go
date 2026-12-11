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
bad = fn() Count { number_from_string[Count](1 + 2) }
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
	p.appendRecordedCallOverloadDiagnostics()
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
