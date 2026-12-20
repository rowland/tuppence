package main

import "testing"

func TestInitializedLoopNative(t *testing.T) {
	checkEmbedded(t, `down = fn(x: Int) Int { for n = x; n > 0 { n - 1 } }
rotate = fn(x: Int, y: Int, k: Int) Int {
 first, _, _ = for a, b, n = (x, y, k); n > 0 { (b, a, n - 1) }
 first
}
advance = fn(x: Int, y: Int, k: Int) Int {
 _, second, _ = for a, b, n = (x, y, k); n > 0 { (b, a + b, n - 1) }
 second
}
main = fx() {
 debug(down(-3))
 debug(down(0))
 debug(down(5))
 debug(rotate(11, 22, 0))
 debug(rotate(11, 22, 1))
 debug(rotate(11, 22, 2))
 debug(rotate(11, 22, 10001))
 debug(advance(0, 1, 0))
 debug(advance(0, 1, 5))
}`, "-3\n0\n0\n11\n22\n11\n22\n1\n8\n")
}
