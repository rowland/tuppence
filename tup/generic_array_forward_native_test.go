package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestUnusedGenericDefinitions(t *testing.T) {
	checkEmbedded(t, `Code = Int
unused[a] = fn(x: a) a { x }
Code.hidden[a] = fn(x: a) a { x }
Code.visible[a]: fn(x: a) a { x }
main = fx() _ { debug(7) }`, "7\n")
}

func TestGenericArrayForwardNative(t *testing.T) {
	const providers = `push[a] = fn(xs: []a, item: a) []a { shl(xs, item) }
front[a] = fn(xs: []a, item: a) []a { xs.shr(item) }
back[a] = fn(xs: []a, item: a) []a { xs << item }
relay[t] = fn(buf: []t, x: t) []t { front(buf, x) }
bridge = fn(buf: []Byte, x: Byte) []Byte { buf.relay(x) }
choose[a] = fn(xs: []a, item: a) []a { shl(xs, item) }
choose = fn(xs: []Byte, item: Byte) []Byte { xs >> item }
selected = fn(xs: []Byte, item: Byte) []Byte { choose(xs, item) }
specialized[a] = fn(xs: []a, item: a) []a { choose(xs, item) }
`
	const forward, reverse = "65\n66\n", "66\n65\n"
	var loops, calls, want string
	for _, tc := range []struct{ name, update, output string }{
		{"collect", "push(out, b)", forward},
		{"reverse", "out.front(b)", reverse},
		{"operator", "back(out, b)", forward},
		{"mixed", "out.bridge(b)", reverse},
		{"overload", "selected(out, b)", reverse},
		{"specialization", "specialized(out, b)", reverse},
	} {
		loops += strings.NewReplacer("collect", tc.name, "push(out, b)", tc.update).Replace(arrayForwardLoop)
		calls += "debug(" + tc.name + "(2).read(0))\ndebug(" + tc.name + "(2).read(1))\n"
		want += tc.output
	}
	checkEmbedded(t, providers+loops+stringLoopReader+"main = fx() _ {\n"+calls+"}", want)
}

func TestGenericArrayForwardReject(t *testing.T) {
	const push = `push[a] = fn(xs: []a, item: a) []a { relay(xs, item) }
`
	for _, tc := range []struct{ name, body string }{
		{"cycle", "push(buf, x)"},
		{"identity", "buf"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			relay := "relay[t] = fn(buf: []t, x: t) []t { " + tc.body + " }\n"
			a := embeddedFixture(t, push+relay+arrayForwardLoop+stringLoopReader+`main = fx() _ { debug(collect(2).read(0)) }`)
			var stderr bytes.Buffer
			if status := run([]string{"-t", a.app}, &stderr); status != 0 || stderr.Len() != 0 {
				t.Fatalf("check: %d %s", status, stderr.String())
			}
			const diagnostic = "app.tup:8:17: CGEN_UNSUPPORTED: expected a byte array update provider"
			if status := run([]string{"-o", a.exe, a.app}, &stderr); status != 1 || !strings.Contains(stderr.String(), diagnostic) {
				t.Fatalf("build: %d %s", status, stderr.String())
			}
			noBodyFile(t, stagedC(a.app))
			noBodyFile(t, a.exe)
		})
	}
}
