package main

import "testing"

func TestMixedLoopSwapNative(t *testing.T) {
	checkEmbedded(t, `count = fn(n: Int) Int {
    text = "A\0é"
    _, _, i = for aa, bb, j = (array(Byte, 0), array(Byte, 2), n); j > 0 {
        pos = j - 1
        item = text[pos] || { return -9 }
        (bb << item, aa, pos)
    }
    i
}
main = fx() _ { debug(count(0)) debug(count(4)) debug(count(5)) }`, "0\n0\n-9\n")
}

func TestMixedLoopGuardedCountNative(t *testing.T) {
	checkEmbedded(t, `count = fn(n: Int) Int {
    text = "AB"
    i, _ = for j, out = (0, array(Byte, 1)); j < n {
        pos = j + 0
        b = text[pos] || { return -7 }
        (j + 1, out << b)
    }
    i
}
main = fx() _ { debug(count(0)) debug(count(2)) debug(count(3)) }`, "0\n2\n-7\n")
}
