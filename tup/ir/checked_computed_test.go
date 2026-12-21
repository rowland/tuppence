package ir

import (
	"strings"
	"testing"
)

func TestCheckedComputedChain(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, `Int = type(internal.I64)
identity = fn(x: Int) Int { x }
main = fx() _ {
 a = identity(42)
 b = identity(a)
 debug(b)
}
debug = fx(n: Int) Int { n }`)
	id, main := p.Functions[0], p.Functions[1].StraightLine
	if !p.Valid() || id.StraightLine == nil || id.StraightLine.Result != 1 || id.StraightLine.Operations[0].Uses[0].Parameter != 1 || main == nil || main.Result != 3 {
		t.Fatal(p.Dump())
	}
	for j, op := range main.Operations[1:] {
		if op.Uses[0].Definition != j+1 || op.Plan.Arguments[0].Source != (CallArgument{Type: id.Result}) {
			t.Fatal(op)
		}
	}
	main.Operations[1].Uses[0].Definition = 2
	if p.Valid() {
		t.Fatal("accepted self-reference")
	}
}

func TestCheckedComputedReturns(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, `Int = type(internal.I64)
value = fn() Int { -42 }
keep = fn(left: Int, right: Int) Int { left }
chain = fn(x: Int) Int {
 a = value()
 b = keep(right: x, left: a)
 b
}
run = fn(x: Int) Int {
 a = chain(x)
 keep(a, a)
}`)
	if !p.Valid() {
		t.Fatal(p.Dump())
	}
	for _, f := range p.Functions[:4] {
		if f.StraightLine == nil || f.StraightLine.Result == 0 {
			t.Fatal(p.Dump())
		}
	}
	c := p.Functions[0].StraightLine.Operations[0]
	ops := p.Functions[2].StraightLine.Operations
	if c.Integer == nil || !c.Integer.LiteralNegated || c.Result != p.Functions[0].Result || ops[1].Plan.Arguments[0].Parameter != 1 || ops[1].Uses[1].Definition != 1 || ops[2].Uses[0].Definition != 2 {
		t.Fatal(p.Dump())
	}
	ops[2].Uses[0].Definition = 1
	if p.Valid() {
		t.Fatal("accepted another definition")
	}
}

func TestCheckedComputedMismatch(t *testing.T) {
	p, r := buildSelectiveFunctions(t, "lib", "", `Int = type(internal.I64)
Other = type(internal.I64)
value = fn() Int { 1 }
other = fn(x: Other) Other { x }
run = fn() Other {
 a = value()
 other(a)
}`)
	if !p.Valid() || len(r.Diagnostics) != 1 || r.Diagnostics[0].Code != "BODY_CALL_UNRESOLVED" {
		t.Fatal(r.Formatted)
	}
}

func TestCheckedComputedMismatchAfterRest(t *testing.T) {
	p, r := buildSelectiveFunctions(t, "lib", "", `Int = type(internal.I64)
Other = type(internal.I64)
value = fn() Int { 1 }
other = fn(x: Other) Other { x }
log = fx(args: ...Int) Int { 0 }
run = fx() Other {
 log(1, 2)
 a = value()
 other(a)
}`)
	if !p.Valid() || len(r.Diagnostics) != 1 || r.Diagnostics[0].Code != "BODY_CALL_UNRESOLVED" || r.Diagnostics[0].Origin.Primary != p.Calls[len(p.Calls)-1].Origin.Primary {
		t.Fatal(r.Formatted)
	}
}

func TestCheckedComputedEffects(t *testing.T) {
	const provider = `Int: type(internal.I64)
emit: fx(x: Int) Int { x }`
	for _, effect := range []string{"fn", "fx"} {
		p, r := buildSelectiveFunctions(t, "lib", provider, `lib = import("lib")
Int = lib.Int
run = `+effect+`(x: Int) Int {
 a = lib.emit(x)
 b = lib.emit(x)
 lib.emit(a)
 b
}`)
		if !p.Valid() {
			t.Fatal(p.Dump())
		}
		b := p.Functions[1].StraightLine
		if effect == "fn" {
			if b != nil || len(r.Diagnostics) != 3 {
				t.Fatal(r.Formatted)
			}
			for i, d := range r.Diagnostics {
				if d.Code != "BODY_EFFECT" || d.Origin.Primary != p.Calls[i].Origin.Primary {
					t.Fatal(r.Formatted)
				}
			}
			continue
		}
		if len(r.Diagnostics) != 0 || b == nil || b.Result != 4 {
			t.Fatal(p.Dump())
		}
		for i, op := range b.Operations[:3] {
			if op.Effect != Effectful || op.Plan.Function != p.Functions[0].ID || i > 0 && op.Call == b.Operations[i-1].Call {
				t.Fatal(op)
			}
		}
	}
}

func TestCheckedComputedEffectAfterFailedPlan(t *testing.T) {
	for _, body := range []string{
		"Other {\n log(1, 2)\n a = emit()\n a\n}",
		"Int {\n log(1, 2)\n emit()\n}",
		"Int {\n missing()\n emit()\n}",
	} {
		src := `Int = type(internal.I64)
Other = type(internal.I64)
log = fx(args: ...Int) Int { 0 }
emit = fx() Int { 1 }
run = fn() ` + body
		p, r := buildSelectiveFunctions(t, "lib", "", src)
		b := p.Functions[2].StraightLine
		want := []string{"BODY_EFFECT:emit()"}
		// The rest call is selected even though its plan is not executable.
		if strings.Contains(body, "log(") {
			want = []string{"BODY_EFFECT:log(1, 2)", "BODY_EFFECT:emit()"}
		}
		if strings.HasPrefix(body, "Other") {
			want = append(want, "BODY_RESULT_MISMATCH:a")
		}
		if !p.Valid() || b != nil && len(b.Operations) != 0 || len(r.Diagnostics) != len(want) {
			t.Fatalf("%s: %v", body, r.Formatted)
		}
		for j, d := range r.Diagnostics {
			if s := d.Origin.Primary; d.Code+":"+src[s.Start:s.End] != want[j] {
				t.Errorf("%s: wrong diagnostic: %v", body, r.Formatted)
			}
		}
	}
}

func TestCheckedComputedInvalidResult(t *testing.T) {
	for _, tc := range []struct{ tail, code string }{
		{"a", "BODY_RESULT_MISMATCH"},
		{"9223372036854775808", "BODY_INTEGER_RANGE"},
	} {
		t.Run(tc.code, func(t *testing.T) {
			for _, caller := range []string{"fn", "fx"} {
				src := `Int = type(internal.I64)
Other = type(internal.I64)
emit = fx() Int { 1 }
take = fn(x: Int) Int { x }
run = ` + caller + `() Other {
 a = emit()
 take(a)
 ` + tc.tail + `
}`
				p, r := buildSelectiveFunctions(t, "lib", "", src)
				ds := r.Diagnostics
				if caller == "fn" {
					if len(ds) == 0 || ds[0].Code != "BODY_EFFECT" || ds[0].Origin.Primary != p.Calls[0].Origin.Primary {
						t.Errorf("lost effect diagnostic: %v", r.Formatted)
						continue
					}
					ds = ds[1:]
				}
				if !p.Valid() || p.Functions[2].StraightLine != nil || len(ds) != 1 || ds[0].Code != tc.code {
					t.Fatal(r.Formatted)
				}
				if span := ds[0].Origin.Primary; src[span.Start:span.End] != tc.tail {
					t.Fatal(span)
				}
			}
		})
	}
}

func TestCheckedComputedTerminalCallMismatch(t *testing.T) {
	for _, kind := range []string{"fn", "fx"} {
		src := `Int = type(internal.I64)
Other = type(internal.I64)
value = fn() Int { 1 }
emit = ` + kind + `(x: Int) Int { x }
run = fn() Other {
 a = value()
 emit(a)
}`
		p, r := buildSelectiveFunctions(t, "lib", "", src)
		codes := map[string]bool{}
		for _, d := range r.Diagnostics {
			codes[d.Code] = true
		}
		if !p.Valid() || p.Functions[2].StraightLine != nil || !codes["BODY_RESULT_MISMATCH"] || codes["BODY_EFFECT"] != (kind == "fx") {
			t.Errorf("%s: %v", kind, r.Formatted)
		}
	}
}

func TestCheckedComputedConstantLocal(t *testing.T) {
	p := buildParsedSignatureTestProgram(t, `Int = type(internal.I64)
value = fn() Int {
 a = -42
 a
}`)
	b := p.Functions[0].StraightLine
	if !p.Valid() || b == nil || b.Result != 2 || b.Operations[1].Uses[0].Definition != 1 {
		t.Fatal(p.Dump())
	}
	b.Operations[1].Effect = Effectful
	if p.Valid() {
		t.Fatal("accepted effectful reference")
	}
}
