package main

import "testing"

func TestNamedArrayRelayNative(t *testing.T) {
	const forward, reverse = "65\n66\n", "66\n65\n"
	const main = `main = fx() _ {
    value = collect(2)
    debug(value.read(0))
    debug(value.read(1))
}`
	for _, tc := range []struct{ name, body, want string }{
		{"positional_append", "shl(xs, item)", forward},
		{"positional_prepend", "shr(xs, item)", reverse},
		{"named", "shl(x: item, xs: xs)", forward},
		{"ordered", "shl(xs: xs, x: item)", forward},
		{"mixed", "shl(xs, x: item)", forward},
		{"ordinal", "shl(1: item, 0: xs)", forward},
		{"ufcs", "xs.shl(x: item)", forward},
		{"prepend", "shr(x: item, xs: xs)", reverse},
	} {
		for _, form := range []struct{ name, signature string }{
			{"generic", "push[a] = fn(xs: []a, item: a) []a"},
			{"concrete", "push = fn(xs: []Byte, item: Byte) []Byte"},
		} {
			t.Run(form.name+"/"+tc.name, func(t *testing.T) {
				push := form.signature + " { " + tc.body + " }\n"
				checkEmbedded(t, push+arrayForwardLoop+stringLoopReader+main, tc.want)
			})
		}
	}
}
