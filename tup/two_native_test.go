package main

import (
	"strings"
	"testing"
)

const flipSource = `flip = fn(n: Int) String {
    digits = "A\0é"
    cap = n + 0
    reversed, count = for acc, size = (array(Byte, cap), 0); size < n {
        digit = size + 0
        b = digits[digit] || { return "!" }
        (acc << b, size + 1)
    }
    source = String(reversed)
    ordered, _ = for out, remaining = (array(Byte, cap), count); remaining > 0 {
        i = remaining - 1
        next = source[i] || { return "?" }
        (out << next, i)
    }
    String(ordered)
}
`

func TestDependentStringLoopsNative(t *testing.T) {
	checkEmbedded(t, flipSource+stringLoopReader+`main = fx() _ {
    debug(flip(0).read(0))
    debug(flip(4).read(0))
    debug(flip(4).read(1))
    debug(flip(4).read(2))
    debug(flip(4).read(3))
    debug(flip(5).read(0))
}`, "-1\n169\n195\n0\n65\n33\n")
}

func TestDependentStringLoopsSecondFailure(t *testing.T) {
	late := strings.Replace(flipSource, "i = remaining - 1", "i = remaining + 0", 1)
	checkEmbedded(t, late+stringLoopReader+`main = fx() _ { debug(flip(4).read(0)) }`, "63\n")
}
