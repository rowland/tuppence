package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestMixedLoopRejectShiftOverload(t *testing.T) {
	t.Parallel()
	const source = `shl = fn(xs: []Byte, b: Byte) []Byte { xs }
count = fn(n: Int) Int {
    text = "AB"
    i, _ = for j, out = (0, array(Byte, 1)); j < n {
        pos = j + 0
        b = text[pos] || { return -7 }
        (j + 1, out << b)
    }
    i
}
main = fx() _ { debug(count(2)) }`
	for _, form := range []string{"out << b", "shl(out, b)", "out.shl(b)"} {
		t.Run(form, func(t *testing.T) {
			a := embeddedFixture(t, strings.Replace(source, "out << b", form, 1))
			var stderr bytes.Buffer
			if status := run([]string{"-t", a.app}, &stderr); status != 0 || stderr.Len() != 0 {
				t.Fatalf("check: %d %s", status, stderr.String())
			}
			if status := run([]string{"-o", a.exe, a.app}, &stderr); status != 1 || !strings.Contains(stderr.String(), "app.tup:7:17: CGEN_UNSUPPORTED: expected a built-in byte array append") {
				t.Fatalf("build: %d %s", status, stderr.String())
			}
			noBodyFile(t, stagedC(a.app))
			noBodyFile(t, a.exe)
		})
	}
}
