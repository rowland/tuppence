package ir

import "testing"

func TestRestSelectorDeclarationMismatch(t *testing.T) {
	const src = `Int = Word
pick[Int, Int] = fn(item: Int) Int { item }
pick[Int, Int] = fn(args: ...Int) Int { 0 }
`
	_, report := compileNestedLiteralMain(t, src)
	if len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "BOUNDED_SELECTOR_MISMATCH" {
		t.Fatalf("expected wrong selector, not duplicate signature: %v", report.Formatted)
	}
}

func TestRestSelectorCallPrefix(t *testing.T) {
	const src = `Int = Word
Alias = Int
pick[Int, Int] = fn(item: Int) Int { item }
pick[Int, ...Alias] = fn(args: ...Int) Int { 0 }
choose = fn(x: Int) Int { pick[Int, ...Alias](x) }
`
	p, report := compileNestedLiteralMain(t, src)
	if len(report.Diagnostics) != 0 || !p.Valid() || len(p.Calls) != 1 {
		t.Fatalf("build failed: %v\n%s", report.Formatted, p.Dump())
	}
	call := p.Calls[0]
	if call.SelectorRest != 2 || len(call.SelectorTypes) != 2 || call.SelectorTypes[0] != call.SelectorTypes[1] {
		t.Fatalf("expected alias of the result in rest slot 2: %+v", call)
	}
	ids := p.FindCallCandidates(call)
	if len(ids) != 1 {
		t.Fatalf("rest candidates: %v", ids)
	}
	rest, _ := p.Functions.Find(ids[0])
	if !rest.hasRest() {
		t.Fatal("fixed overload selected by rest selector")
	}
	call.SelectorRest = 0
	if callMatchesOverloadSelectorPrefix(call, rest) {
		t.Fatal("fixed selector matched rest")
	}
	ids = p.FindCallCandidates(call)
	if len(ids) != 1 || ids[0] == rest.ID {
		t.Fatalf("fixed candidates: %v", ids)
	}
	call.SelectorTypes = call.SelectorTypes[:1]
	if !callMatchesOverloadSelectorPrefix(call, rest) {
		t.Fatal("result-only prefix excluded rest")
	}
}

func TestRestSelectorInvalidPositions(t *testing.T) {
	for _, selectors := range []string{"...Int", "Int, ...Int, ...Int", "Int, ...Int, Int"} {
		src := "Int = Word\nchoose = fn(x: Int) Int { pick[" + selectors + "](x) }\n"
		p, report := compileNestedLiteralMain(t, src)
		if len(p.Calls) != 0 || len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "CALL_SELECTOR_UNSUPPORTED" || report.Diagnostics[0].Origin.Primary.Start == 0 {
			t.Errorf("%s: got %v", selectors, report.Formatted)
		}
	}
	call := CallExpr{ID: 1, Scope: 1, Name: "pick", Origin: testOrigin(), SelectorTypes: []TypeID{1, 1, 1}}
	for _, pos := range []int{-1, 1, 4} {
		call.SelectorRest = pos
		if call.Valid() {
			t.Errorf("accepted malformed rest position %d", pos)
		}
	}
	call.SelectorRest = 2
	if !call.Valid() {
		t.Fatal("rest before final slot rejected")
	}
	call.SelectorTypes = append(call.SelectorTypes, 1)
	if call.Valid() {
		t.Fatal("two slots after rest accepted")
	}
	call.SelectorTypes = call.SelectorTypes[:3]
	call.SelectorRest = 3
	if !call.Valid() {
		t.Fatal("valid rest prefix rejected")
	}
	call.SelectorTypes[2] = 0
	if call.Valid() {
		t.Fatal("missing rest element type accepted")
	}
}
func TestRestSelectorDeclarationPrefix(t *testing.T) {
	for _, tc := range []struct{ prefix, code string }{
		{"", "OVERLOAD_SELECTORS_REQUIRED"},
		{"[Int]", "OVERLOAD_SELECTORS_INSUFFICIENT"},
	} {
		src := "Int = Word\npick" + tc.prefix + " = fn(item: Int) Int { item }\npick" + tc.prefix + " = fn(args: ...Int) Int { 0 }\n"
		_, report := compileNestedLiteralMain(t, src)
		if len(report.Diagnostics) != 2 || report.Diagnostics[0].Code != tc.code || report.Diagnostics[1].Code != tc.code {
			t.Errorf("want %s for each declaration, got %v", tc.code, report.Formatted)
		}
	}
}
