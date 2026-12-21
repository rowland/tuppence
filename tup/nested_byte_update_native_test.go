package main

import (
	"fmt"
	"strings"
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
	for _, before := range []string{"pos =", "b = text"} {
		t.Run("early_alias/"+before, func(t *testing.T) {
			src := strings.Replace(program, before, "start = out\n        "+before, 1)
			checkEmbedded(t, fmt.Sprintf(src, "twice = push(push(item: b, xs: start), b)"), "-1\n65\n65\n66\n66\n-1\n33\n-1\n")
		})
	}
	const both = `start = out
        item = b
        base = start
        payload = item
        `
	for _, tc := range []struct{ name, aliases, inner, outer, want string }{
		{"direct", "", "push(item: b, xs: out)", "push(%s, b)", "AABB"},
		{"byte_alias", "item = b\n        ", "push(item: item, xs: out)", "push(%s, item)", "AABB"},
		{"array_alias", "start = out\n        ", "push(item: b, xs: start)", "push(%s, b)", "AABB"},
		{"both_chained", both, "push(item: payload, xs: base)", "%s.front(item: payload)", "BAAB"},
		{"ufcs", "", "out.front(item: b)", "%s.front(item: b)", "BBAA"},
		{"append_prepend", "", "push(xs: out, item: b)", "%s.front(item: b)", "BAAB"},
		{"prepend_append", "", "out.front(b)", "push(item: b, xs: %s)", "BAAB"},
		{"labels", "", "push(item: b, xs: out)", "push(xs: %s, item: b)", "AABB"},
	} {
		want := "-1\n"
		for i := range tc.want {
			want += fmt.Sprintf("%d\n", tc.want[i])
		}
		check := func(form, body string) {
			t.Run(tc.name+"/"+form, func(t *testing.T) {
				checkEmbedded(t, fmt.Sprintf(program, tc.aliases+body), want+"-1\n33\n-1\n")
			})
		}
		check("named", "next = "+tc.inner+"\n        twice = "+fmt.Sprintf(tc.outer, "next"))
		check("nested", "twice = "+fmt.Sprintf(tc.outer, tc.inner))
	}
}
