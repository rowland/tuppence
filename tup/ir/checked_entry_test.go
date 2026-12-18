package ir

import "testing"

func TestCheckedEntryReturnEffect(t *testing.T) {
	p, r := buildSelectiveFunctions(t, "lib", `Int: type(internal.I64)
emit: fx(x: Int) Int { x }`, `lib = import("lib")
Int = lib.Int
main = fn() _ { return lib.emit(42) }`)
	if !p.Valid() || len(r.Diagnostics) != 1 || r.Diagnostics[0].Code != "BODY_EFFECT" || p.Functions[1].StraightLine != nil {
		t.Fatal(p.Dump())
	}
}

func TestCheckedEntryResult(t *testing.T) {
	const prefix = `Int = type(internal.I64)
Other = type(internal.I64)
debug = fx(x: Int) Int { x }
id = fn(x: Int) Int { x }
other = fn() Other { 9 }
main = `
	for _, tc := range []struct {
		body  string
		other bool
	}{
		{"fx() { debug(42) }", false},
		{"fx() Int { 7 }", false},
		{"fn() Int { 7 }", false},

		{"fx() _ { 7 }", false},
		{"fn() _ { 7 }", false},
		{"fx() _ { x = 7\n x }", false},

		{"fn() _ { return 7 }", false},
		{"fx() _ { return debug(42) }", false},
		{"fn() Int { return id(7) }", false},

		{"fn() _ { id(7) }", false},
		{"fx() _ { x = other()\n x }", true},
	} {
		t.Run(tc.body, func(t *testing.T) {
			p := buildParsedSignatureTestProgram(t, prefix+tc.body)
			f := p.Functions[3]
			b := f.StraightLine
			want, wrong := p.Functions[1].Result, p.Functions[2].Result
			if tc.other {
				want, wrong = wrong, want
			}
			if b == nil || b.Unsupported.Valid() || b.Result == 0 || b.Result != len(b.Operations) || !p.Valid() {
				t.Fatalf("pending=%v result=%v body=%+v", f.ResultPending, f.Result, b)
			}
			op := &b.Operations[b.Result-1]
			if op.Result != want {
				t.Fatalf("got %d want %d", op.Result, want)
			}
			op.Result = wrong
			if p.Valid() {
				t.Fatal("accepted wrong terminal type")
			}
		})
	}
}
