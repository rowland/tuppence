package main

import "testing"

func TestSwitchRegionsNative(t *testing.T) {
	checkEmbedded(t, `bump = fn(x: Int) Int { x + 1 }
choose = fn(x: Int, base: Int) Int {
 switch bump(base) {
  2, 8 { bump(x) }
  16 { max_digits(x, base) }
  10 { switch x { 0 { 4 } else { x } } }
  else { x - 1 }
 }
}
main = fx() {
 debug(choose(10, 1))
 debug(choose(20, 7))
 debug(choose(0, 9))
 debug(choose(-7, 9))
 debug(choose(11, 3))
 debug(choose(1, 15))
}`, "11\n21\n4\n-7\n10\n64\n")
}
