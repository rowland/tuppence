package ir

import "testing"

func TestCrossFunctionComparisonCallee(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, conditionalTypes+`first = fn(n: Int) Int { if n < 0 { 1 } else { 2 } }
second = fn(n: Int) Int { if n < 1 { 3 } else { 4 } }`)
	if !p.Valid() || len(p.Calls) != 2 || p.Functions[2].Conditional == nil || p.Functions[3].Conditional == nil {
		t.Fatal(p.Dump())
	}
	p.Calls[1].Callee = p.Calls[0].ID
	if p.Valid() {
		t.Fatal("accepted cross-function comparison callee")
	}
}
