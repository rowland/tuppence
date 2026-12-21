package main

import (
	"fmt"
	"testing"
)

func TestLinearByteUpdateNative(t *testing.T) {
	const program = `%s { %s(x: item, xs: xs) }
copy = fn(n: Int) String {
    text = "AB"
    _, result = for i, out = (0, array(Byte, 1)); i < n {
        pos = i + 0
        b = text[pos] || { return "!" }
        next = push(item: b, xs: out)
        %s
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
	const named = "twice = push(next, b)\n        (i + 1, twice)"
	for _, provider := range []struct{ name, signature string }{
		{"generic", "push[a] = fn(xs: []a, item: a) []a"},
		{"concrete", "push = fn(xs: []Byte, item: Byte) []Byte"},
	} {
		for _, tc := range []struct{ name, op, step, want string }{
			{"append_append", "shl", named, "AABB"},
			{"prepend_prepend", "shr", named, "BBAA"},
			{"alias", "shl", "alias = next\n        twice = push(alias, b)\n        (i + 1, twice)", "AABB"},
			{"inline", "shl", "(i + 1, push(next, b))", "AABB"},
			{"append_prepend", "shl", "(i + 1, next >> b)", "BAAB"},
			{"prepend_append", "shr", "(i + 1, next << b)", "BAAB"},
		} {
			t.Run(provider.name+"/"+tc.name, func(t *testing.T) {
				want := "-1\n"
				for i := range tc.want {
					want += fmt.Sprintf("%d\n", tc.want[i])
				}
				checkEmbedded(t, fmt.Sprintf(program, provider.signature, tc.op, tc.step), want+"-1\n33\n-1\n")
			})
		}
	}
}
