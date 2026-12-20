package main

import "testing"

func TestCarriedReceiverHomePrecedence(t *testing.T) {
	checkEmbedded(t, `digit = fn(n: Int, mod: Int) Int { (n.int()).mod(mod) }
down = fn(n: Int, mod: Int) Int { for x = n; x > 0 { x.mod(mod) } }
sum = fn(n: Int, base: Int) Int {
 _, total = for x, acc = (n, 0); x != 0 {
  mod = base.int()
  digit = x.int().mod(mod).abs()
  (x / base, acc + digit)
 }
 total
}
main = fx() {
 debug(digit(-123,10))
 debug(down(120,10))
 debug(sum(-123,10))
}`, "-3\n0\n6\n")
}

func TestChainedCarriedReceiver(t *testing.T) {
	checkEmbedded(t, `digit_sum = fn(x: Int, base: Int) Int {
 _, total = for n, acc = (x, 0); n != 0 {
  digit = n.mod(base).abs().int()
  (n / base, acc + digit)
 }
 total
}
plain = fn(n: Int, base: Int) Int { int(abs(mod(n,base))) }
main = fx() {
 debug(plain(-123,10))
 debug(digit_sum(-123,10))
 debug(digit_sum(0,10))
 debug(digit_sum(-9223372036854775808,16))
}
`, "3\n6\n0\n8\n")
}

func TestCarriedReceiver(t *testing.T) {
	checkEmbedded(t, `digit_sum = fn(x: Int, base: Int) Int {
 _, total = for n, acc = (x, 0); n != 0 {
  digit = n.mod(base)
  magnitude = digit.abs()
  (n / base, acc + magnitude)
 }
 total
}
main = fx() {
 debug(digit_sum(-123,10))
 debug(digit_sum(0,10))
 debug(digit_sum(255,16))
}
`, "6\n0\n30\n")
}
