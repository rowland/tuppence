package main

import (
	"fmt"
	"testing"
)

func TestLabeledLoopUpdateNative(t *testing.T) {
	const program = `%s { %s(x: item, xs: xs) }
copy = fn(n: Int) String {
    text = "AB"
    _, result = for i, out = (0, array(Byte, 1)); i < n {
        pos = i + 0
        b = text[pos] || { return "!" }
        (i + 1, %s)
    }
    String(result)
}
` + stringLoopReader + `main = fx() _ {
    value = copy(2)
    debug(read(value, 0))
    debug(read(value, 1))
    debug(read(value, 2))
}`
	const forward, reverse = "65\n66\n-1\n", "66\n65\n-1\n"
	for _, form := range []struct{ name, signature string }{
		{"concrete", "push = fn(xs: []Byte, item: Byte) []Byte"},
		{"generic", "push[a] = fn(xs: []a, item: a) []a"},
	} {
		for _, tc := range []struct{ name, op, update, want string }{
			{"positional", "shl", "push(out, b)", forward},
			{"positional_prepend", "shr", "push(out, b)", reverse},
			{"ufcs_positional", "shl", "out.push(b)", forward},
			{"named", "shl", "push(item: b, xs: out)", forward},
			{"ordered", "shl", "push(xs: out, item: b)", forward},
			{"mixed", "shl", "push(out, item: b)", forward},
			{"ordinal", "shl", "push(1: b, 0: out)", forward},
			{"ufcs_named", "shl", "out.push(item: b)", forward},
			{"ufcs_ordinal", "shl", "out.push(1: b)", forward},
			{"named_prepend", "shr", "push(item: b, xs: out)", reverse},
		} {
			t.Run(form.name+"/"+tc.name, func(t *testing.T) {
				checkEmbedded(t, fmt.Sprintf(program, form.signature, tc.op, tc.update), tc.want)
			})
		}
	}
}
