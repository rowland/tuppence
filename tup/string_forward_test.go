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

func TestStringSignatureNative(t *testing.T) {
	t.Run("no-reader", func(t *testing.T) {
		checkEmbedded(t, `Text = String
skip = fn(text: Text, n: Int) Int { n }
identity = fn(text: String) String { text }
tag = fx(text: String) String {
 debug(3)
 text
}
mark = fx(n: Int) Int {
 debug(n)
 n
}
main = fx() _ {
 debug(skip("first", 0))
 debug(skip(n: mark(1), text: tag("unused")))
 debug(identity("also unused").skip(2))
}`, "0\n1\n3\n1\n2\n")
	})
	t.Run("borrowed", func(t *testing.T) {
		checkEmbedded(t, stringLoopReader+`first = fn(s: String, n: Int) Int { second(s, n) }
second = fn(s: String, n: Int) Int { read(s, n) }
identity = fn(text: String) String { text }
main = fx() _ {
 a = "A" + "B"
 b = identity(a)
 debug(first(n: 1, s: b))
 debug(a.first(0))
 debug(identity("C" + "D").first(1))
}`, "66\n65\n68\n")
	})
}
