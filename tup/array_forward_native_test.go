package main

import (
	"bytes"
	"strings"
	"testing"
)

const arrayForwardLoop = `collect = fn(n: Int) String {
    text = "AB"
    _, result = for i, out = (0, array(Byte, 0)); i < n {
        pos = i + 0
        b = text[pos] || { return "!" }
        (i + 1, push(out, b))
    }
    String(result)
}
`

func TestArrayForwardNative(t *testing.T) {
	const providers = `push = fn(xs: []Byte, item: Byte) []Byte { shl(xs, item) }
front = fn(xs: []Byte, item: Byte) []Byte { xs >> item }
relay = fn(buf: []Byte, x: Byte) []Byte { front(buf, x) }
back = fn(xs: []Byte, item: Byte) []Byte { xs.shl(item) }
first = fn(xs: []Byte, item: Byte) []Byte { shr(xs, item) }
last = fn(xs: []Byte, item: Byte) []Byte { xs << item }
head = fn(xs: []Byte, item: Byte) []Byte { xs.shr(item) }
`
	const forward, reverse = "65\n66\n", "66\n65\n"
	var loops, calls, want string
	for _, tc := range []struct{ name, update, output string }{
		{"collect", "push(out, b)", forward},
		{"reverse", "out.relay(b)", reverse},
		{"viaLeftCall", "back(out, b)", forward},
		{"viaRight", "first(out, b)", reverse},
		{"viaLeft", "last(out, b)", forward},
		{"viaRightCall", "head(out, b)", reverse},
	} {
		loops += strings.NewReplacer("collect", tc.name, "push(out, b)", tc.update).Replace(arrayForwardLoop)
		calls += "debug(" + tc.name + "(2).read(0))\ndebug(" + tc.name + "(2).read(1))\n"
		want += tc.output
	}
	checkEmbedded(t, providers+loops+stringLoopReader+"main = fx() _ {\n"+calls+"}", want)
}

func TestArrayForwardSelectedNative(t *testing.T) {
	checkEmbedded(t, `shl = fn(xs: []Byte, item: Byte) []Byte { internal.prepend(xs, item) }
relay = fn(buf: []Byte, x: Byte) []Byte { buf << x }
push = fn(xs: []Byte, item: Byte) []Byte { xs.relay(item) }
`+arrayForwardLoop+stringLoopReader+`main = fx() _ {
    debug(collect(2).read(0))
    debug(collect(2).read(1))
}`, "66\n65\n")
}

func TestArrayForwardReject(t *testing.T) {
	for _, tc := range []struct{ name, providers, diagnostic string }{
		{"cycle", `push = fn(xs: []Byte, item: Byte) []Byte { relay(xs, item) }
relay = fn(xs: []Byte, item: Byte) []Byte { push(xs, item) }
`, "app.tup:8:17: CGEN_UNSUPPORTED: expected a byte array update provider"},
		{"unrelated stub", `push = fn(xs: []Byte, item: Byte) []Byte { shl(xs, item) }
unused = fn(xs: []Byte, item: Byte) []Byte { xs }
`, "CGEN_UNSUPPORTED: other primary-module declarations are not emitted yet"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := embeddedFixture(t, tc.providers+arrayForwardLoop+stringLoopReader+`main = fx() _ { debug(collect(2).read(0)) }`)
			var stderr bytes.Buffer
			if status := run([]string{"-t", a.app}, &stderr); status != 0 || stderr.Len() != 0 {
				t.Fatalf("check: %d %s", status, stderr.String())
			}
			if status := run([]string{"-o", a.exe, a.app}, &stderr); status != 1 || !strings.Contains(stderr.String(), tc.diagnostic) {
				t.Fatalf("build: %d %s", status, stderr.String())
			}
			noBodyFile(t, stagedC(a.app))
			noBodyFile(t, a.exe)
		})
	}
}
