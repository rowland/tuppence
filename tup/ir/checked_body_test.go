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
	// Reject the write even on a partial body. The original x still resolves;
	// only an independently missing argument should fail argument lowering.
	for _, body := range []string{
		"keep(x, missing)", "keep(missing, x)", "keep(a: x, b: missing)",
		"keep(x, 1)\n 42.5", "keep(x, 1)\n 42", "42", "keep(x, 1)\n if x { 1 } else { 2 }",
		"keep(x, 1)", "keep(1, x)", "keep(x, x)", "keep(x, 1)\n keep(2, x)",
	} {
		t.Run(body, func(t *testing.T) {
			p, report := buildSelectiveFunctions(t, "lib", "", prefix+body+"\n}\n")
			want := "BODY_DUPLICATE_BINDING"
			calls := strings.Count(body, "keep(")
			if strings.Contains(body, "missing") {
				want += ",PARSED_CALL_ARGS_UNSUPPORTED"
				calls = 0
			}
			var codes []string
			for _, d := range report.Diagnostics {
				codes = append(codes, d.Code)
			}
			if strings.Join(codes, ",") != want || len(p.Calls) != calls || !p.Valid() || p.Functions[1].StraightLine != nil {
				t.Fatalf("want %s and %d calls, got %v, calls=%d", want, calls, report.Formatted, len(p.Calls))
			}
		})
	}
}

func TestCheckedBodyPartialDuplicate(t *testing.T) {
	for _, body := range []string{
		"x = 1\n x = 2\n if x { 1 } else { 2 }",
		"x = 1\n x = 2\n 42.5",
		"x = 1\n x = keep(keep(1))\n 42.5",
		"x = 1\n x = 2\n keep(1)\n if x { 1 } else { 2 }",
		"x = 1\n x = 2\n missing()",
	} {
		t.Run(body, func(t *testing.T) {
			src := "Word = type(internal.I64)\nwork = fn() Word {\n " + body + "\n}\nkeep = fn(v: Word) Word { v }"
			p, report := buildSelectiveFunctions(t, "lib", "", src)
			if len(report.Diagnostics) != 1 || report.Diagnostics[0].Code != "BODY_DUPLICATE_BINDING" || len(p.Functions) < 2 || !p.Valid() || p.Functions[0].StraightLine != nil {
				t.Fatalf("%v\n%s", report.Formatted, p.Dump())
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
