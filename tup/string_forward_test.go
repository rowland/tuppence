package main

import "testing"

const stringForwardSource = `convert = fn(x: Int, base: Int) String {
    digits = "0123456789ABCDEF"
    max_chars = base + 0
    reversed, _, count = for acc, n, size = (array(Byte, max_chars), x, 0); n != 0 {
        digit = n.mod(base).abs().int()
        b = digits[digit] || { return "invalid digit access" }
        (acc << b, n / base, size + 1)
    }
    source = String(reversed)
    ordered, _ = for out, remaining = (array(Byte, max_chars), count); remaining > 0 {
        i = remaining - 1
        next = source[i] || { return "invalid digit access" }
        (out << next, i)
    }
    String(ordered)
}
wrap = fn(x: Int, base: 10) String { convert(x, base) }
`

func TestStringForwardNative(t *testing.T) {
	checkEmbedded(t, stringForwardSource+stringLoopReader+`main = fx() _ {
    debug(read(wrap(Int(-123), 10), 0))
    debug(read(wrap(Int(-123), 10), 1))
    debug(read(wrap(Int(-123), 10), 2))
    debug(read(wrap(Int(-123), 10), 3))
    debug(wrap(base: 16, x: 255).read(0))
}`, "49\n50\n51\n-1\n70\n")
}
