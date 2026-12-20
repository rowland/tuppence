package main

import "testing"

func TestStringLoopParameterNative(t *testing.T) {
	checkEmbedded(t, `reverse = fn(source: String, n: Int) String {
    ordered, _ = for out, remaining = (array(Byte, n), n); remaining > 0 {
        i = remaining - 1
        next = source[i] || { return "!" }
        (out << next, i)
    }
    String(ordered)
}
`+stringLoopReader+`main = fx() _ {
    debug(reverse("AB", 2).read(0))
    debug(reverse("AB", 2).read(1))
    debug(reverse("AB", 3).read(0))
    debug(reverse("", 0).read(0))
    debug(reverse(reverse("A\0é", 4), 4).read(1))
    debug(reverse(reverse("A\0é", 4), 4).read(3))
}`, "66\n65\n33\n-1\n0\n169\n")
}
