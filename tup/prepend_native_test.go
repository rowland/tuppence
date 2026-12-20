package main

import (
	"strings"
	"testing"
)

func TestArrayPrependNative(t *testing.T) {
	const source = `reverse = fn(n: Int) String {
    text = "A\0é"
    _, result = for i, out = (0, array(Byte, 0)); i < n {
        pos = i + 0
        b = text[pos] || { return "!" }
        (i + 1, UPDATE)
    }
    String(result)
}
main = fx() _ {
    text = reverse(4)
    debug(read(text, 0))
    debug(read(text, 1))
    debug(read(text, 2))
    debug(read(text, 3))
    debug(read(text, 4))
    debug(read(reverse(0), 0))
    debug(read(reverse(5), 0))
}`
	for _, tc := range []struct{ provider, expr string }{
		{"", "out >> b"}, {"", "shr(out, b)"}, {"", "out.shr(b)"},
		{"front[a] = fn(xs: []a, x: a) []a { internal.prepend(xs, x) }\n", "out.front(b)"},
		// The selected body, not the operator spelling, determines the operation.
		{"shl = fn(xs: []Byte, x: Byte) []Byte { internal.prepend(xs, x) }\n", "out << b"},
	} {
		t.Run(tc.expr, func(t *testing.T) {
			checkEmbedded(t, tc.provider+stringLoopReader+strings.Replace(source, "UPDATE", tc.expr, 1), "169\n195\n0\n65\n-1\n-1\n33\n")
		})
	}
}
