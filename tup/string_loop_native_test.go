package main

import "testing"

const stringLoopReader = `read = fn(text: String, i: Int) Int {
    b = text[i] || { return -1 }
    int(b)
}
`

func TestStringLoopForwardNative(t *testing.T) {
	checkEmbedded(t, `copy = fn(n: Int) String {
    text = "AB"
    _, result = for j, out = (0, array(Byte, 1)); j < n {
        pos = j + 0
        b = text[pos] || { return "!" }
        (j + 1, out << b)
    }
    String(result)
}
`+stringLoopReader+`main = fx() _ {
    debug(read(copy(0), 0))
    debug(read(copy(2), 0))
    debug(read(copy(2), 1))
    debug(read(copy(2), 2))
    debug(read(copy(3), 0))
    debug(read(copy(3), 1))
}`, "-1\n65\n66\n-1\n33\n-1\n")
}

func TestStringLoopReverseNative(t *testing.T) {
	checkEmbedded(t, `flip = fn(n: Int) String {
    source = "AB"
    ordered, _ = for out, remaining = (array(Byte, 2), n); remaining > 0 {
        i = remaining - 1
        next = source[i] || { return "\0!" }
        (out << next, i)
    }
    String(ordered)
}
`+stringLoopReader+`main = fx() _ {
    debug(read(i: 0, text: flip(2)))
    debug(read(i: 1, text: flip(2)))
    debug(read(flip(0), 0))
    debug(read(flip(3), 0))
    debug(read(flip(3), 1))
}`, "66\n65\n-1\n0\n33\n")
}
