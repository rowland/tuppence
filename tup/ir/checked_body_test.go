package ir

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestCheckedBodyAttemptStatus(t *testing.T) {
	// A nested result outside the checked scalar subset remains unsupported.
	const src = `Word = type(internal.I64)
Small = type(internal.I32)
run = fn(x: Word) Word { keep(x) }
nested = fn(x: Small) Small {
 y = 1
 small(small(x))
}
keep = fn(x: Word) Word { x }
small = fn(x: Small) Small { x }`
	p := buildParsedSignatureTestProgram(t, src)
	checked, failed := p.Functions[0].StraightLine, p.Functions[1].StraightLine
	if checked == nil || checked.Result != 1 || failed == nil || !failed.Unsupported.Valid() ||
		failed.Result != 0 || len(failed.Operations) != 0 || p.Functions[2].StraightLine == nil || !p.Valid() {
		t.Fatal(p.Dump())
	}
	at := failed.Unsupported
	dump := p.Dump()
	if src[at.Start:at.End] != "small(small(x))" || strings.Count(dump, "checked_body owner=") != 3 ||
		!strings.Contains(dump, fmt.Sprintf("checked_body owner=%d scope=%d result=0 unsupported=%v\n", failed.Owner, failed.Scope, at)) {
		t.Fatal(dump)
	}
	failed.Operations = checked.Operations
	if p.Valid() {
		t.Fatal("accepted operations on unsupported body")
	}
}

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
	if ops[0].Effect != Effectful || len(ops[0].Uses) != 0 || ops[2].Effect != Effectful || ops[2].Uses[0].Parameter != 1 || ops[2].Uses[1].Definition != 2 || ops[4].Uses[0].Definition != 4 || ops[4].Uses[1].Definition != 2 || ops[4].Uses[2].Parameter != 1 {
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
	p, report := buildSelectiveFunctions(t, "lib", "", `Word = type(internal.I64)
get = fx() Word { 1 }
main = fx() _ {
 x = -7
 unused = get()
 put(x)
}
put = fx(x: Word) Word { x }`)
	if len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "BODY_UNUSED_BINDING" || p.Functions[1].StraightLine != nil || len(p.Calls) != 2 || !p.Valid() {
		t.Fatalf("%v\n%s", report.Formatted, p.Dump())
	}
}

func TestCheckedBodyRepeatedEffects(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, `Word = type(internal.I64)
put = fx(x: Word) Word { x }
run = fx() Word {
 x = 7
 put(x)
 put(x)
 put(x)
}`)
	b := p.Functions[1].StraightLine
	if b == nil || b.Result != 4 || !p.Valid() {
		t.Fatal(p.Dump())
	}
	for i, op := range b.Operations[1:] {
		prev := b.Operations[i]
		if op.Call == prev.Call || op.Origin.Start <= prev.Origin.Start || op.Plan.Function != p.Functions[0].ID || op.Effect != Effectful || op.Uses[0].Definition != 1 {
			t.Fatal(op)
		}
	}
	p.Functions[1].Effect = EffectPure
	if p.Valid() {
		t.Fatal("accepted a pure owner of effectful calls")
	}
}

func TestCheckedBodyShadowedHead(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, `Word = type(internal.I64)
get = fx() Word { 1 }
run = fx(get: Word) Word { get() }`)
	b := p.Functions[1].StraightLine
	if b == nil || !b.Unsupported.Valid() || b.UnsupportedCall.Valid() || len(b.Operations) != 0 || b.Result != 0 || !p.Valid() {
		t.Fatalf("shadowed get must not capture outer function: %+v", b)
	}
}

func TestCheckedBodyDuplicateArguments(t *testing.T) {
	const prefix = `Word = type(internal.I64)
keep = fn(a: Word, b: Word) Word { a }
work = fn() Word {
 x = 1
 x = 2
 `
	for _, tc := range []struct{ body, code string }{
		{"keep(x, missing)", "PARSED_CALL_ARGS_UNSUPPORTED"},
		{"keep(missing, x)", "PARSED_CALL_ARGS_UNSUPPORTED"},
		{"keep(a: x, b: missing)", "PARSED_CALL_ARGS_UNSUPPORTED"},
		{"keep(x, 1)\n 42.5", "PARSED_CALL_ARGS_UNSUPPORTED"},
		{"keep(x, 1)\n 42", "BODY_DUPLICATE_BINDING"},
		{"42", "BODY_DUPLICATE_BINDING"},
		{"keep(x, 1)\n if x { 1 } else { 2 }", "PARSED_CALL_ARGS_UNSUPPORTED"},
		{"keep(x, 1)", "BODY_DUPLICATE_BINDING"},
		{"keep(1, x)", "BODY_DUPLICATE_BINDING"},
		{"keep(x, x)", "BODY_DUPLICATE_BINDING"},
		{"keep(x, 1)\n keep(2, x)", "BODY_DUPLICATE_BINDING"},
	} {
		t.Run(tc.body, func(t *testing.T) {
			p, report := buildSelectiveFunctions(t, "lib", "", prefix+tc.body+"\n}\n")
			if len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != tc.code || len(p.Calls) != 0 || !p.Valid() {
				t.Fatalf("want only %s and no calls, got %v, calls=%v", tc.code, report.Formatted, p.Calls)
			}
		})
	}
}

func TestCheckedBodyPartialDuplicate(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		attempted  bool
	}{
		{"branch", "x = 1\n x = 2\n if x { 1 } else { 2 }", false},
		{"float literal", "x = 1\n x = 2\n 42.5", false},
		{"nested RHS before unsupported tail", "x = 1\n x = keep(keep(1))\n 42.5", true},
		{"unrelated call before branch", "x = 1\n x = 2\n keep(1)\n if x { 1 } else { 2 }", true},
		{"unresolved terminal", "x = 1\n x = 2\n missing()", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "Word = type(internal.I64)\nwork = fn() Word {\n " + tc.body + "\n}\nkeep = fn(v: Word) Word { v }"
			p, report := buildSelectiveFunctions(t, "lib", "", src)
			if len(report.Diagnostics) != 0 || len(p.Functions) < 2 || !p.Valid() {
				t.Fatalf("%v\n%s", report.Formatted, p.Dump())
			}
			b := p.Functions[0].StraightLine
			if (b != nil) != tc.attempted || b != nil && (!b.Unsupported.Valid() || b.Result != 0 || len(b.Operations) != 0) {
				t.Fatalf("partial body: %+v", b)
			}
		})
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
