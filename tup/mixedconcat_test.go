package main

import "testing"

func TestConcatBytesPackedReceiverNative(t *testing.T) {
	checkEmbedded(t, flipSource+stringLoopReader+`main = fx() _ {
    debug(("A\0" + "é").read(1 + 1))
    debug((flip(4) + flip(2)).read(5))
}`, "195\n65\n")
}

func TestConcatBytesPackedNative(t *testing.T) {
	checkEmbedded(t, flipSource+stringLoopReader+`main = fx() _ {
    debug(read(add("-", flip(4)), 0))
    debug(read(add("-", flip(4)), 1))
    debug(read(add(flip(4), flip(2)), 2))
    debug(read(add(flip(4), flip(2)), 5))
    debug(read(add(flip(0), flip(5)), 0))
    debug(read(add(flip(0), flip(0)), 0))
}`, "45\n169\n0\n65\n33\n-1\n")
}
