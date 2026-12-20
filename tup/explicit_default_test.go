package main

import (
	"bytes"
	"strings"
	"testing"
)

const explicitDefaultHelper = `scale = fn(x: Int, base: 10) Int { x * base }
`

func TestExplicitDefaultFormalNative(t *testing.T) {
	checkEmbedded(t, explicitDefaultHelper+`main = fx() _ {
    debug(scale(3, 4))
    debug(scale(base: 2, x: 7))
}`, "12\n14\n")
}

func TestExplicitDefaultFormalOmitted(t *testing.T) {
	checkEmbedded(t, explicitDefaultHelper+`main = fx() _ {
    debug(scale(3, 4))
    debug(scale(7))
    debug(scale(2, 6))
}`, "12\n70\n12\n")
}

func TestMaxDigitsOmittedDefault(t *testing.T) {
	checkEmbedded(t, explicitDefaultHelper+`capacity = fn(v: Int) Int { v.max_digits() }
main = fx() _ {
    debug(scale(3, 4))
    debug(max_digits(Int(7)))
    debug(max_digits(Int(7), 2))
    debug(max_digits(x: Int(-9223372036854775808)))
    debug(max_digits(0: Int(0)))
    debug(capacity(42))
}`, "12\n20\n64\n20\n20\n20\n")
}

func TestGenericSwitchUnboundDefaultRejected(t *testing.T) {
	t.Parallel()
	a := embeddedFixture(t, explicitDefaultHelper+`main = fx() _ {
    debug(scale(3, 4))
    debug(max_digits(7))
}`)
	var stderr bytes.Buffer
	if status := run([]string{"-o", a.exe, a.app}, &stderr); status != 1 || !strings.Contains(stderr.String(), "app.tup:4:") || !strings.Contains(stderr.String(), "CGEN_UNSUPPORTED") {
		t.Fatalf("build: %d %s", status, stderr.String())
	}
	noBodyFile(t, stagedC(a.app))
	noBodyFile(t, a.exe)
}
