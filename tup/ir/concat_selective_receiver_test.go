package ir

import "testing"

func TestConcatBytesSelectiveLocalReceiver(t *testing.T) {
	const lib = `Byte: type(internal.U8)
String: type([]Byte)
add: fn(a: String, b: String) String { a }
`
	const prefix = `(String) = import("lib")
add = fn(a: String, b: String) String { b }
run = fn() String {
 a = "A"
 b = "B"
 `
	for _, tc := range []struct {
		expr string
		file FileID
	}{
		{"a.add(b)", 1},
		{"add(a, b)", 2},
		{"a + b", 2},
	} {
		t.Run(tc.expr, func(t *testing.T) {
			p, d := buildSelectiveFunctions(t, "lib", lib, prefix+tc.expr+"\n}\n")
			f, _ := functionByName(p, "run")
			if !p.Valid() || len(d.Diagnostics) != 0 || !p.StringForward(f.ID) || len(f.StraightLine.Operations) != 3 {
				t.Fatalf("diagnostics=%v body=%+v", d.Formatted, f.StraightLine)
			}
			op := f.StraightLine.Operations[2]
			c, ok := p.findCall(op.Call)
			if !ok || c.Name != "add" || c.stringReceiver() != (tc.expr == "a.add(b)") {
				t.Fatalf("unexpected call: %+v", c)
			}
			target, ok := p.findFunction(op.Plan.Function)
			if !ok || target.Origin.Primary.File != tc.file {
				t.Errorf("stored plan provider=%v, want file %d", target.Origin, tc.file)
			}
			for _, q := range []IndexedProgram{p, p.Query().program} {
				ids := q.FindCallCandidates(c)
				if len(ids) != 1 {
					t.Errorf("indexed=%t candidates=%v", q.index != nil, ids)
					continue
				}
				fn, _ := q.findFunction(ids[0])
				if fn.Origin.Primary.File != tc.file {
					t.Errorf("indexed=%t provider=%v, want file %d", q.index != nil, fn.Origin, tc.file)
				}
				if plan, ok := q.ResolveCallPlan(c, ids[0]); !ok || plan.Function != op.Plan.Function {
					t.Errorf("indexed=%t plan=%v, stored=%v", q.index != nil, plan.Function, op.Plan.Function)
				}
			}
		})
	}
}
