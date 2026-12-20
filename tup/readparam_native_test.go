package main

import "testing"

func TestStringIndexParameterNative(t *testing.T) {
	checkEmbedded(t, `read = fn(text: String, i: Int) Int {
    b = text[i] || { return -1 }
    int(b)
}
main = fx() _ {
    debug(read("A\0é", 0))
    debug(read("A\0é", 1))
    debug(read("A\0é", 2))
    debug(read("A\0é", 3))
    debug(read("A\0é", 4))
    debug(read("", 0))
    debug(read(i: 1, text: "XY"))
    debug(read("Z", -1))
}`, "65\n0\n195\n169\n-1\n-1\n89\n-1\n")
}
