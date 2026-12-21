package main

import "testing"

func TestLocalArrayRelayNative(t *testing.T) {
	const program = `collect = fn(n: Int) String {
    text = "AB"
    _, result = for i, out = (0, array(Byte, 1)); i < n {
        pos = i + 0
        b = text[pos] || { return "!" }
        start = out
        twice = push(push(item: b, xs: start), b)
        (i + 1, twice)
    }
    String(result)
}
` + stringLoopReader + `main = fx() _ {
    value = collect(2)
    debug(read(value, 0))
    debug(read(value, 1))
    debug(read(value, 2))
    debug(read(value, 3))
    debug(read(value, 4))
}`
	const appendBytes, prependBytes = "65\n65\n66\n66\n-1\n", "66\n66\n65\n65\n-1\n"
	const both = `source = xs
    value = item
    base = source
    payload = value
    `
	const relay = `front[t] = fn(buf: []t, x: t) []t {
    input = buf
    input.shr(x: x)
}
`
	for _, form := range []struct{ name, signature string }{
		{"generic", "push[a] = fn(xs: []a, item: a) []a"},
		{"concrete", "push = fn(xs: []Byte, item: Byte) []Byte"},
	} {
		for _, tc := range []struct{ name, providers, body, want string }{
			{"control_append", "", "shl(x: item, xs: xs)", appendBytes},
			{"control_prepend", "", "xs.shr(x: item)", prependBytes},
			{"array", "", "source = xs\n    shl(x: item, xs: source)", appendBytes},
			{"byte", "", "value = item\n    xs.shr(x: value)", prependBytes},
			{"both_labeled", "", both + "shl(x: payload, xs: base)", appendBytes},
			{"both_ufcs", "", both + "base.shr(x: payload)", prependBytes},
			{"control_chain", "front[t] = fn(buf: []t, x: t) []t { buf.shr(x: x) }\n", "front(x: item, buf: xs)", prependBytes},
			{"chain", relay, "value = item\n    front(x: value, buf: xs)", prependBytes},
		} {
			t.Run(form.name+"/"+tc.name, func(t *testing.T) {
				push := form.signature + " {\n    " + tc.body + "\n}\n"
				checkEmbedded(t, tc.providers+push+program, tc.want)
			})
		}
	}
}
