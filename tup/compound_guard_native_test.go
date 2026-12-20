package main

import "testing"

func TestStringLoopCompoundGuardNative(t *testing.T) {
	const convert = `convert = fn(x: Int, base: Int) String {
    if base < 2 || base > 16 { return "invalid base" }
    zero = Int(0)
    if x == zero { return "0" }
    digits = "0123456789ABCDEF"
    max_chars = base + 0
    reversed, _, count = for acc, n, size = (array(Byte, max_chars), x, 0); n != zero {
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
` + stringLoopReader
	t.Run("bounds", func(t *testing.T) {
		checkEmbedded(t, convert+`main = fx() _ {
    debug(read(convert(Int(0), 1), 8))
    debug(read(convert(Int(0), 17), 8))
    debug(read(convert(Int(0), 2), 0))
    debug(read(convert(Int(15), 16), 0))
    debug(read(convert(Int(-123), 10), 0))
    debug(read(convert(Int(-123), 10), 1))
    debug(read(convert(Int(-123), 10), 2))
    debug(read(convert(Int(-123), 10), 3))
}`, "98\n98\n48\n70\n49\n50\n51\n-1\n")
	})

	// A nearer comparison changes the right operand, not the branch rules.
	t.Run("lexical", func(t *testing.T) {
		checkEmbedded(t, `gt? = fn(a: Int, b: Int) Bool { internal.lt?(a.0, b.0) }
`+convert+`main = fx() _ {
    debug(read(convert(Int(0), 10), 8))
    debug(read(convert(Int(0), 17), 0))
}`, "98\n48\n")
	})
}
