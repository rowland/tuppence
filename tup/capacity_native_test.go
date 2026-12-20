package main

import "testing"

func TestStringLoopComputedCapacityNative(t *testing.T) {
	checkEmbedded(t, `collect = fn(n: Int, initial: Int) String {
    text = "A\0é"
    cap = initial + 0
    _, result = for j, out = (0, array(Byte, cap)); j < n {
        pos = j + 0
        b = text[pos] || { return "!" }
        (j + 1, out << b)
    }
    String(result)
}
`+stringLoopReader+`main = fx() _ {
    debug(collect(0, 2).read(0))
    debug(collect(4, 0).read(1))
    debug(collect(4, 1).read(2))
    debug(collect(4, 4).read(3))
    debug(collect(5, 1).read(0))
}`, "-1\n0\n195\n169\n33\n")
}
