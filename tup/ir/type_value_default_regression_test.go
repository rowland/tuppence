package ir

import "testing"

func TestDefaultRejectsTypeDeclarationAsValue(t *testing.T) {
	p := defaultExpressionProgram()
	if !p.Valid() {
		t.Fatal("nonliteral value default must be valid")
	}
	p.Expressions[0].Declaration = 20
	if p.Valid() {
		t.Fatal("type declaration must not be accepted as a value expression default")
	}
}
