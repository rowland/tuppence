package ir

import (
	"strings"
	"testing"
)

func TestParsedCallRejectedOrder(t *testing.T) {
	const pre = "Int = type ()\nput[b] = fn(xs: []b, x: b) []b { xs }\n"
	const a = "other = fn(x: Int) Int { absent[Int](x) }\n"
	const b = "f[a] = fn(xs: []a, x: a) []a { put(xs) }\n"
	c := strings.Replace(a, "other", "another", 1)
	e := strings.Replace(b, "f[a]", "g[a]", 1)
	for _, body := range []string{a + b, b + a, a + b + c + e, b + a + e + c, b + e + a + c} {
		src := pre + body
		p, d := buildSelectiveFunctions(t, "lib", "", src)
		n := strings.Count(body, "absent")
		if !p.Valid() || len(p.Calls) != n || len(d.Diagnostics) != 2*n || len(p.Diagnostics) != 2*n {
			t.Fatal(d.Formatted)
		}
		for _, call := range p.Calls {
			if call.Name != "absent" {
				t.Fatal(call.Name)
			}
		}
		offset := len(pre)
		for i, line := range strings.Split(strings.TrimSuffix(body, "\n"), "\n") {
			site, code := "absent[Int](x)", "OVERLOAD_CALL_UNRESOLVED"
			if strings.Contains(line, "put(xs)") {
				site, code = "put(xs)", "GENERIC_ARRAY_MISMATCH"
			}
			start := offset + strings.Index(line, site)
			for _, diag := range []Diagnostic{p.Diagnostics[i], d.Diagnostics[i]} {
				at := diag.Origin.Primary
				if diag.Code != code || int(at.Start) != start || int(at.End) != start+len(site) || diag.resolutionSlot != 0 {
					t.Fatalf("site %d: %+v; %v", i, diag, d.Formatted)
				}
			}
			offset += len(line) + 1
		}
	}
}
