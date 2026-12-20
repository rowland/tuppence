package main

import "testing"

func TestConcatBytesTypedReceiver(t *testing.T) {
	checkEmbedded(t, flipSource+stringLoopReader+`join = fn(a: String, b: String) String { a.add(b) }
main = fx() _ {
 a = flip(2)
 b = flip(4)
 c = a.add(b)
 debug(read(add(a,b), 0))
 debug((a+b).read(1))
 debug(a.add(b).read(2))
 debug(c.read(3))
 debug(join(a,b).read(4))
 debug(a.add(a).read(3))
 debug(c.read(6))
}`, "0\n65\n169\n195\n0\n65\n-1\n")
}

func TestConcatBytesLiteralLocals(t *testing.T) {
	checkEmbedded(t, stringLoopReader+`main = fx() _ {
 a = "A\0"
 b = "é"
 debug(read(add(a,b), 0))
 debug((a+b).read(1))
 debug(a.add(b).read(2))
 debug(a.add(b: b).read(3))
 debug(a.add(a).read(4))
}`, "65\n0\n195\n169\n-1\n")
}

func TestConcatBytesOperatorNative(t *testing.T) {
	checkEmbedded(t, stringLoopReader+`main = fx() _ {
    debug(read("-" + "123", 0))
    debug(read("A\0" + "é", 1 + 1))
    debug(read("-" + "12" + "3", 3))
    debug(read("" + "", 0))
}`, "45\n195\n51\n-1\n")
}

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
