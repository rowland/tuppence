package main

import (
	"fmt"
	"testing"
)

func TestNestedByteUpdateNative(t *testing.T) {
	const program = `push[a] = fn(xs: []a, item: a) []a { shl(x: item, xs: xs) }
front[a] = fn(xs: []a, item: a) []a { shr(x: item, xs: xs) }
copy = fn(n: Int) String {
    text = "AB"
    _, result = for i, out = (0, array(Byte, 1)); i < n {
        pos = i + 0
        b = text[pos] || { return "!" }
        %s
        (i + 1, twice)
    }
    String(result)
}
` + stringLoopReader + `main = fx() _ {
    empty = copy(0)
    debug(read(empty, 0))
    value = copy(2)
    debug(read(value, 0))
    debug(read(value, 1))
    debug(read(value, 2))
    debug(read(value, 3))
    debug(read(value, 4))
    failed = copy(3)
    debug(read(failed, 0))
    debug(read(failed, 1))
}`
	for _, tc := range []struct{ name, inner, outer, want string }{
		{"direct", "push(item: b, xs: out)", "push(%s, b)", "AABB"},
		{"ufcs", "out.front(item: b)", "%s.front(item: b)", "BBAA"},
		{"append_prepend", "push(xs: out, item: b)", "%s.front(item: b)", "BAAB"},
		{"prepend_append", "out.front(b)", "push(item: b, xs: %s)", "BAAB"},
		{"labels", "push(item: b, xs: out)", "push(xs: %s, item: b)", "AABB"},
	} {
		want := "-1\n"
		for i := range tc.want {
			want += fmt.Sprintf("%d\n", tc.want[i])
		}
		check := func(form, body string) {
			t.Run(tc.name+"/"+form, func(t *testing.T) {
				checkEmbedded(t, fmt.Sprintf(program, body), want+"-1\n33\n-1\n")
			})
		}
		check("named", "next = "+tc.inner+"\n        twice = "+fmt.Sprintf(tc.outer, "next"))
		check("nested", "twice = "+fmt.Sprintf(tc.outer, tc.inner))
	}
}
