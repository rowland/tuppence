package ir

import "testing"

func TestParsedCallRejectedOrder(t *testing.T) {
	const pre = "Int = type ()\nput[b] = fn(xs: []b, x: b) []b { xs }\n"
	const a = "other = fn(x: Int) Int { absent[Int](x) }\n"
	const b = "f[a] = fn(xs: []a, x: a) []a { put(xs) }\n"
	for _, pair := range []string{a + b, b + a} {
		p, d := buildSelectiveFunctions(t, "lib", "", pre+pair)
		if !p.Valid() || len(p.Calls) != 1 || p.Calls[0].Name != "absent" || len(d.Diagnostics) != 2 || d.Diagnostics[0].Origin.Primary.Start >= d.Diagnostics[1].Origin.Primary.Start {
			t.Errorf("%v", d.Formatted)
		}
	}
}
