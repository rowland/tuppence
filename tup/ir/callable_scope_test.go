package ir

import "testing"

func TestCallableBoundaryScope(t *testing.T) {
	for _, producer := range []string{"produce = fn(x: Word) fn(Word) Word {identity}", "produce[t] = fn(x:t) fn(t) t {identity}"} {
		for _, operand := range []string{"produce(x)", "a", "b"} {
			prefix := ""
			if operand != "produce(x)" {
				prefix = "a = produce(x)\n "
				if operand == "b" {
					prefix += "b = a\n "
				}
			}
			for _, tc := range []struct{ local, head, tail, code string }{
				{"identity = x", "take", ", identity", "BODY_CALL_UNRESOLVED"},
				{"take = x", "take", ", identity", "PARSED_CALL_LOCAL_UNSUPPORTED"},
				{"z = x", "pair", ", z", ""},
				{"z = x", "triple", ", z, identity", ""},
			} {
				src := `Word = type(internal.I64)
identity = fn(v: Word) Word {v}
` + producer + `
take = fn(cb: fn(Word) Word, other: fn(Word) Word) Word {0}
pair = fn(cb: fn(Word) Word, z: Word) Word {z}
triple = fn(cb: fn(Word) Word, z: Word, other: fn(Word) Word) Word {z}
run = fn(x:Word) Word {` + tc.local + "\n " + prefix + tc.head + "(" + operand + tc.tail + ")}"
				p, d := buildSelectiveFunctions(t, "lib", "", src)
				if !p.Valid() {
					t.Fatal(src, d.Formatted)
				}
				if tc.code != "" {
					if len(d.Diagnostics) != 1 || d.Diagnostics[0].Code != tc.code || len(p.Calls) > 1 && len(p.FindCallCandidates(p.Calls[1])) > 0 {
						t.Errorf("%s %s: %v", tc.local, operand, d.Formatted)
					}
					continue
				}
				if len(d.Diagnostics) != 0 || len(p.Calls) != 2 || len(p.FindCallCandidates(p.Calls[1])) != 1 {
					t.Errorf("%s %s: %v", tc.head, operand, d.Formatted)
					continue
				}
				c := p.Calls[1]
				if c.Arguments[1].Callback != nil || c.Arguments[1].Type != p.Calls[0].Arguments[0].Type || c.Arguments[0].FromCall.Valid() != (operand == "produce(x)") {
					t.Fatal("wrong provenance", c.Arguments)
				}
			}
		}
	}
}
