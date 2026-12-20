package main

import (
	"strings"
	"testing"
)

func TestDependentStringLoopsReorderedNative(t *testing.T) {
	const middle = `    length, again = for size, acc = (0, array(Byte, cap)); size < count {
        digit = size + 0
        b = source[digit] || { return "*" }
        (size + 1, acc << b)
    }
    text = String(again)
`
	src := strings.NewReplacer("    ordered, _", middle+"    ordered, _", "cap), count", "cap), length", "source[i]", "text[i]", "cap = n + 0", "cap = n - n").Replace(flipSource)
	checkEmbedded(t, src+stringLoopReader+`main = fx() _ {
    debug(flip(0).read(0))
    debug(flip(4).read(0))
    debug(flip(4).read(2))
    debug(flip(4).read(3))
    debug(flip(5).read(0))
}`, "-1\n169\n0\n65\n33\n")
}
