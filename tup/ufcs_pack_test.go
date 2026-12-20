package main

import "testing"

func TestStringLoopReceiverNative(t *testing.T) {
	checkEmbedded(t, `collect = fn(n: Int) String {
    text = "\0é"
    _, result = for j, out = (0, array(Byte, 0)); j < n {
        pos = j + 0
        b = text[pos] || { return "!" }
        (j + 1, out << b)
    }
    String(result)
}
`+stringLoopReader+`main = fx() _ {
    debug(collect(0).read(0))
    debug(collect(3).read(0))
    debug(collect(3).read(1))
    debug(collect(3).read(2))
    debug(collect(4).read(0))
}`, "-1\n0\n195\n169\n33\n")
}
