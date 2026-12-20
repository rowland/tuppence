package main

import "testing"

func TestDependentLoopTerminalConditional(t *testing.T) {
	checkEmbedded(t, `convert = fn(x: Int, base: Int) String {
    if base < 2 || base > 16 { return "invalid base" }
    zero = Int(0)
    if x == zero { return "0" }
    digits = "0123456789ABCDEF"
    neg = x < zero
    max_chars = max_digits(x, base) + if neg { 1 } else { 0 }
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
    magnitude = String(ordered)
    if neg { "-" + magnitude } else { magnitude }
}
read = fn(text: String, i: Int) Int {
    b = text[i] || { return -1 }
    int(b)
}
main = fx() _ {
 debug(read(convert(Int(-26), 16), 0))
 debug(read(convert(Int(-26), 16), 1))
 debug(read(convert(Int(-26), 16), 2))
 debug(read(convert(Int(26), 16), 0))
 debug(read(convert(Int(26), 16), 1))
 debug(read(convert(Int(26), 16), 2))
}`, "45\n49\n65\n49\n65\n-1\n")
}
