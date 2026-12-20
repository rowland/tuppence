package main

import "testing"

func TestInitializedLoopPrefixNative(t *testing.T) {
	checkEmbedded(t, `digits = fn(x: Int, base: Int) Int {
 zero = Int(0)
 _, total = for n, acc = (x, 0); n != zero { (n / base, acc + 1) }
 total
}
count = fn(x: Int, y: Int) Int {
 start = x + y
 one = Int(1)
 total, _ = for acc, start = (y, start); start > y {
  one = one + y
  (acc + one, start - 1)
 }
 total
}
main = fx() {
 debug(digits(-123,10))
 debug(digits(0,10))
 debug(count(3,2))
}`, "3\n0\n11\n")
}

func TestInitializedLoopStepLocalsNative(t *testing.T) {
	checkEmbedded(t, `sum_down = fn(x: Int) Int {
 total, _ = for acc, remaining = (0, x); remaining > 0 {
  i = remaining - 1
  (acc + i, i)
 }
 total
}
shadow = fn(x: Int) Int {
 total, _ = for acc, n = (0, x); n > 0 {
  n = n - 1
  x = x - n
  (acc + x, n)
 }
 total
}
main = fx() {
 debug(sum_down(0))
 debug(sum_down(1))
 debug(sum_down(5))
 debug(shadow(5))
}`, "0\n0\n10\n15\n")
}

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
