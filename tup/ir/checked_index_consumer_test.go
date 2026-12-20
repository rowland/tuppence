package ir

import (
	"strings"
	"testing"
)

func TestCheckedIndexConsumerOrder(t *testing.T) {
	const unary = "widen = fn(x: Byte) Int { 0 }"
	const direct = "widen(value)"
	const chained = "id(pos).widen(value)"
	for _, tc := range []struct{ name, decl, tail string }{
		{"unary receiver", unary, chained},
		{"binary receiver", "widen = fn(i: Int, x: Byte) Int { i }", chained},
		{"pending", "widen = fn(x: Byte) _ { x }", direct},
		{"any", "widen = fn(x: any) Int { 0 }", direct},
		{"generic", "widen[a] = fn(x: a) Int { 0 }", direct},
		{"rest", "widen = fn(x: ...Byte) Int { 0 }", direct},
		{"curry", unary, "widen(value, *)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := strings.Replace(indexProvider, unary, tc.decl, 1) +
				"id = fn(i: Int) Int { i }\n" + strings.Replace(indexReader, direct, tc.tail, 1) +
				"later = fn(i: Int) Int { id(missing) }\n" +
				"keep = fn(i: Int) Int { id(id(i)) }\n"
			p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
			at := func(text string) Span {
				start := strings.Index(src, text)
				return Span{File: 2, Start: uint32(start), End: uint32(start + len(text))}
			}
			if len(d.Diagnostics) != 2 {
				t.Errorf("diagnostics: %v", d.Formatted)
			} else {
				for j, text := range []string{tc.tail, "id(missing)"} {
					if got := d.Diagnostics[j]; got.Code != "PARSED_CALL_ARGS_UNSUPPORTED" || got.Origin.Primary != at(text) {
						t.Errorf("diagnostic %d: %s %v, want unsupported at %v", j, got.Code, got.Origin.Primary, at(text))
					}
				}
			}
			f, ok := functionByName(p, "read")
			if !ok || !p.Valid() || f.StraightLine != nil && len(f.StraightLine.Operations) != 0 {
				t.Errorf("reader: %+v valid=%v", f.StraightLine, p.Valid())
			}
			calls := p.Calls
			if tc.tail == chained {
				if len(calls) == 0 || calls[0].Name != "id" || calls[0].Origin.Primary != at("id(pos)") {
					t.Fatalf("missing receiver producer: %+v", calls)
				}
				calls = calls[1:]
			}
			if len(calls) != 2 || calls[0].Origin.Primary != at("id(i)") || calls[1].Origin.Primary != at("id(id(i))") ||
				len(calls[1].Arguments) != 1 || calls[1].Arguments[0].FromCall != calls[0].ID {
				t.Errorf("expected only the independent nested calls: %+v", calls)
			}
		})
	}
}
