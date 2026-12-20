package ir

import (
	"strings"
	"testing"
)

const indexProvider = `Int = type(internal.I64)
Byte = type(internal.U8)
String = type([]Byte)
index = fn(s: String, n: Int) !Byte { internal.index(s.0, n.0) }
widen = fn(x: Byte) Int { 0 }
`
const indexReader = `read = fn(pos: Int) Int {
    text = "a\nβ"
    value = text[pos] || { return -7 }
    widen(value)
}
`

func TestCheckedIndex(t *testing.T) {
	p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", indexProvider+indexReader)
	f, _ := functionByName(p, "read")
	if !p.Valid() || len(d.Diagnostics) != 0 || f.StraightLine == nil || f.StraightLine.Result != 3 {
		t.Fatalf("%v body=%+v", d.Formatted, f.StraightLine)
	}
	ops := f.StraightLine.Operations
	s, x, c := ops[0], ops[1], ops[2]
	provider, _ := functionByName(p, "index")
	widen, _ := functionByName(p, "widen")
	if s.StringLiteral == nil || s.StringLiteral.Text != `"a\nβ"` || s.StringLiteral.Value != "a\nβ" || s.Result != provider.Parameters[0].Type ||
		x.Index == nil || x.Index.Function != provider.ID || x.Result != widen.Parameters[0].Type || x.Uses[0].Definition != 1 || x.Uses[1].Parameter != 1 ||
		c.Plan.Function != widen.ID || c.Uses[0].Definition != 2 || c.Plan.Arguments[0].Source.Type != x.Result || c.Result != f.Result {
		t.Fatal(p.Dump())
	}
	ret := x.Index.Fallback
	if ret.Result != f.Result || !ret.Integer.LiteralNegated || ret.Integer.IntegerLiteral.Text != "7" || !strings.Contains(p.Dump(), "bytes=610aceb2") {
		t.Fatal(p.Dump())
	}
}

func TestCheckedIndexMutation(t *testing.T) {
	for name, change := range map[string]func([]BodyOperation){
		"decoded":            func(o []BodyOperation) { o[0].StringLiteral.Value = "" },
		"spelling":           func(o []BodyOperation) { o[0].StringLiteral.Text = `"b\nβ"` },
		"target":             func(o []BodyOperation) { o[1].Index.Function = o[2].Plan.Function },
		"producer":           func(o []BodyOperation) { o[1].Uses[0].Definition = 2 },
		"parameter":          func(o []BodyOperation) { o[1].Uses[1].Parameter = 2 },
		"access":             func(o []BodyOperation) { o[1].Index.Access.Start-- },
		"payload":            func(o []BodyOperation) { o[1].Result = o[2].Result },
		"fallback type":      func(o []BodyOperation) { o[1].Index.Fallback.Result = o[1].Result },
		"fallback sign":      func(o []BodyOperation) { o[1].Index.Fallback.Integer.LiteralNegated = false },
		"fallback magnitude": func(o []BodyOperation) { o[1].Index.Fallback.Integer.IntegerLiteral.Magnitude[0]++ },
		"fallback link":      func(o []BodyOperation) { o[1].Index.Fallback.Uses = o[2].Uses },
		"consumer":           func(o []BodyOperation) { o[2].Uses[0].Definition = 1 },
		"conversion":         func(o []BodyOperation) { o[2].Plan.Arguments[0].Source.Type = o[2].Result },
		"mixed":              func(o []BodyOperation) { o[2].Index = o[1].Index },
	} {
		t.Run(name, func(t *testing.T) {
			p := buildParsedSignatureTestProgram(t, indexProvider+indexReader)
			f, _ := functionByName(p, "read")
			if !p.Valid() || f.StraightLine == nil {
				t.Fatal(p.Dump())
			}
			change(f.StraightLine.Operations)
			if p.Valid() {
				t.Fatal("accepted corrupt checked index")
			}
		})
	}
}

func TestCheckedIndexConsumerRollback(t *testing.T) {
	bad := strings.NewReplacer("read =", "other =", "widen(value)", "pending(value)").Replace(indexReader)
	src := indexProvider + "pending = fn(x: Byte) _ { x }\n" + bad + indexReader
	p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
	f, _ := functionByName(p, "read")
	if !p.Valid() || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != "PARSED_CALL_ARGS_UNSUPPORTED" ||
		len(p.Calls) != 1 || p.Calls[0].Name != "widen" || f.StraightLine == nil || f.StraightLine.Result != 3 || f.StraightLine.Operations[2].Call != p.Calls[0].ID {
		t.Fatal(p.Dump())
	}
}

func TestCheckedIndexRejection(t *testing.T) {
	const unsupported = "PARSED_CALL_ARGS_UNSUPPORTED"
	for _, tc := range []struct{ from, to, code string }{
		{"widen = fn(x: Byte) Int { 0 }", "widen = fn(x: Byte) _ { x }", unsupported},
		{"widen = fn(x: Byte) Int", "widen = fn(x: any) Int", unsupported},
		{"widen = fn(x: Byte) Int", "widen = fn(x: any) Byte", unsupported},
		{"widen = fn(x: Byte)", "widen[a] = fn(x: a)", unsupported},
		{"widen = fn(x: Byte)", "widen = fn(x: ...Byte)", unsupported},
		{"widen = fn(x: Byte)", "widen = fn(x: Byte, y: 0)", unsupported},
		{"widen(value)", "widen(value, *)", unsupported},
		{"text", "index", unsupported}, {"pos", "index", unsupported}, {"value", "widen", "PARSED_CALL_LOCAL_UNSUPPORTED"},
		{"text = ", "text = mut ", unsupported}, {"value = ", "value = mut ", unsupported},
		{"return -7", "return pos", unsupported}, {"return -7", "return 9223372036854775808", unsupported},
		{"index = fn", "index = fx", unsupported}, {"widen = fn", "widen = fx", "BODY_EFFECT"},
		{"widen(value)", "absent(value)", "BODY_CALL_UNRESOLVED"},
		{"widen(value)", "widen(missing)", unsupported},
		{"widen = fn(x: Byte)", "Other = type(internal.U8)\nwiden = fn(x: Other)", "BODY_CALL_UNRESOLVED"},
		{"index = fn(s: String, n: Int) !Byte", "Other = type(internal.U8)\nindex = fn(s: String, n: Int) !Other", unsupported},
		{"value", "index", "success"},
		{"widen = fn(x: Byte) Int { 0 }", "widen = fn(x: Byte) Byte { x }", "BODY_RESULT_MISMATCH"},
	} {
		t.Run(tc.to, func(t *testing.T) {
			src := strings.ReplaceAll(indexProvider+indexReader, tc.from, tc.to)
			p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
			f, ok := functionByName(p, "read")
			if tc.code == "success" {
				if !ok || !p.Valid() || len(d.Diagnostics) != 0 || f.StraightLine == nil || f.StraightLine.Result != 3 {
					t.Fatalf("RHS must see preceding bindings: %v", d.Formatted)
				}
				return
			}
			if !ok || !p.Valid() || len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != tc.code || f.StraightLine != nil && len(f.StraightLine.Operations) != 0 || tc.code == unsupported && len(p.Calls) != 0 {
				t.Fatalf("%v body=%+v calls=%d", d.Formatted, f.StraightLine, len(p.Calls))
			}
		})
	}
}
