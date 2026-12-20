package main

import "testing"

func TestConcatBytesNative(t *testing.T) {
	checkEmbedded(t, stringLoopReader+`main = fx() _ {
    debug(read(add("-", "123"), 0))
    debug(read(add(b: "é", a: "A\0"), 1))
    debug(read(add("A\0", "é"), 2))
    debug(read(add("A\0", "é"), 3))
    debug(read(add("", ""), 0))
    debug(read(add(add("-", "12"), "3"), 3))
}`, "45\n0\n195\n169\n-1\n51\n")
}
