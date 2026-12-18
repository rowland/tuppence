package ir

import "testing"

func TestSSAEntry(t *testing.T) {
	at := Span{File: 1, End: 10}
	p := SSAProgram{Entry: 7, I64: 42, Functions: []SSAFunction{{ID: 7, Effect: Effectful, Origin: at, Blocks: []SSABlock{{ID: 1, Origin: at, Return: SSAReturn{Origin: at}}}}}}
	if err := VerifySSA(p); err != nil {
		t.Fatal(err)
	}
	p.Functions[0].Effect = EffectPure
	if VerifySSA(p) == nil {
		t.Fatal("accepted pure entry")
	}
}
