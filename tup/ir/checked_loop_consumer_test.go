package ir

import (
	"strings"
	"testing"
)

func TestLoopDiagnosticIndexConsumer(t *testing.T) {
	const source = loopTypes + `Byte = type(internal.U8)
String = type([]Byte)
index = fn(s: String, n: Int) !Byte { internal.index(s.0, n.0) }
int = fn(x: Byte) Int { 0 }
add = fn(a: Int,b: Int) Int { internal.add(a.0,b.0) }
id = fn(i: Int) Int { i }
total = fn(n: Int) Int {
    digits = "0123456789ABCDEF"
    _, sum = for i, acc = (n, 0); i > 0 {
        pos = i - 1
        b = digits[pos] || { return -1 }
        (pos, acc + int(b))
    }
    sum
}
later = fn(i: Int) Int { id(missingLater) }
keep = fn(i: Int) Int { id(id(i)) }
`
	for _, tc := range []struct {
		name, from, to string
		sites          []string
	}{
		{"double", "int(b)", "int(b) + int(b)", []string{"int(b)", "int(b)"}},
		{"alias", "pos = i - 1", "pos = i", []string{"int(b)"}},
		{"wrong result", "Byte) Int { 0 }", "Byte) Byte { x }", []string{"int(b)"}},
		{"rejected prefix", "digits = ", "digits = mut ", []string{"int(b)"}},
		{"later step", "pos, acc + int(b)", "int(b), acc + missing", []string{"int(b)", "missing"}},
		{"sibling", "int(b)", "int(b) + missing", []string{"int(b)", "missing"}},
		{"multiple reads", "(pos, acc + int(b))", "c = digits[pos] || { return -1 }\n        (pos, int(b) + int(c))", []string{"int(b)", "int(c)"}},
		{"any", "x: Byte", "x: any", []string{"int(b)"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := strings.Replace(source, tc.from, tc.to, 1)
			p, d := buildSelectiveFunctions(t, "lib", "answer: 1\n", src)
			sites := append(tc.sites, "id(missingLater)")
			if len(d.Diagnostics) != len(sites) {
				t.Errorf("want diagnostics at %v, got %v", sites, d.Formatted)
			} else {
				offset := 0
				for i, site := range sites {
					at := strings.Index(src[offset:], site)
					if at < 0 {
						t.Fatal("missing site", site)
					}
					start := offset + at
					offset = start + len(site)
					code := "PARSED_CALL_ARGS_UNSUPPORTED"
					if site == "missing" {
						code = "BODY_UNDEFINED_IDENTIFIER"
					}
					if got := d.Diagnostics[i]; got.Code != code || got.Origin.Primary != (Span{File: 2, Start: uint32(start), End: uint32(offset)}) {
						t.Errorf("want %s at %d:%d, got %v", code, start, offset, got)
					}
				}
			}
			f, ok := functionByName(p, "total")
			if !ok || f.loop != nil || f.StraightLine != nil || len(f.Parameters) != 1 || !p.Valid() {
				t.Error("invalid rollback", p.Dump())
			}
			if len(p.Calls) != 2 || len(p.Calls[1].Arguments) != 1 || p.Calls[1].Arguments[0].FromCall != p.Calls[0].ID || int(p.Calls[1].Origin.Primary.Start) != strings.Index(src, "id(id(i))") {
				t.Errorf("expected only independent nested calls: %+v", p.Calls)
			}
		})
	}
}
