package ir

import (
	"os"
	"testing"
)

func TestCheckedBodyOperations(t *testing.T) {
	src, err := os.ReadFile("testdata/input/success/checked_body.tup")
	if err != nil {
		t.Fatal(err)
	}
	p := buildParsedSignatureTestProgram(t, string(src))
	b := p.Functions[2].StraightLine
	if b == nil || b.Result != 5 || !p.Valid() {
		t.Fatalf("body %+v", b)
	}
	ops := b.Operations
	if ops[0].Effect != EffectPure || len(ops[0].Uses) != 0 || ops[2].Effect != Effectful || ops[2].Uses[0].Parameter != 1 || ops[2].Uses[1].Definition != 2 || ops[4].Uses[0].Definition != 4 || ops[4].Uses[1].Definition != 2 || ops[4].Uses[2].Parameter != 1 {
		t.Fatal(ops)
	}
	for _, op := range ops {
		for _, u := range op.Uses {
			if u.Name != "" && string(src[u.Origin.Start:u.Origin.End]) != u.Name {
				t.Fatal(u)
			}
		}
	}
}

func TestCheckedBodyCallDefinition(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, `Word = type(internal.I64)
get = fx() Word { 1 }
main = fx() _ {
 x = -7
 unused = get()
 put(x)
}
put = fx(x: Word) Word { x }`)
	b := p.Functions[1].StraightLine
	if b == nil || b.Result != 3 || b.Operations[1].Name != "unused" || !b.Operations[1].Call.Valid() || b.Operations[1].Effect != Effectful || b.Operations[2].Uses[0].Definition != 1 || !p.Valid() {
		t.Fatalf("%+v", b)
	}
}

func TestCheckedBodyShadowedHead(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, `Word = type(internal.I64)
get = fx() Word { 1 }
run = fx(get: Word) Word { get() }`)
	if p.Functions[1].StraightLine != nil {
		t.Fatal("captured outer get through parameter")
	}
}

func TestCheckedBodyIsolation(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, `Word = type(internal.I64)
keep = fn(xs: []Word) []Word { xs }
other = fn(xs: []Word) []Word { keep(xs) }
main = fx() _ {
 missing()
 x = mut 1
 missing()
}`)
	if p.Functions[1].StraightLine != nil {
		t.Error("array body should remain with array analysis")
	}
	b := p.Functions[2].StraightLine
	if b == nil || !b.Unsupported.Valid() || b.Unsupported != p.Calls[1].Origin.Primary || b.Result != 0 || len(b.Operations) != 0 || !p.Valid() {
		t.Fatalf("%+v", b)
	}
}
