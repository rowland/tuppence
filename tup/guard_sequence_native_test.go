package main

import "testing"

func TestGuardSequenceNative(t *testing.T) {
	checkEmbedded(t, `check = fn(x: Int, base: Int) Int {
 if base < 2 || base > 16 { return -1 }
 zero = x - x
 if x == zero { return 1 }
 0
}
main = fx() {
 debug(check(0, 1))
 debug(check(0, 17))
 debug(check(0, 2))
 debug(check(0, 16))
 debug(check(-9223372036854775808, 10))
 debug(check(9223372036854775807, 10))
}`, "-1\n-1\n1\n1\n0\n0\n")
}

func TestGuardSequenceEffects(t *testing.T) {
	checkEmbedded(t, `trace = fx(x: Int) Int { debug(x)
 x }
choose = fx(x: Int) Int {
 a = trace(x)
 if x < 0 { return 10 }
 b = trace(x)
 if b == 0 && a == b { return 20 }
 if b == 1 { return a }
 c = a + b
 if c > 10 { return c }
 b
}
main = fx() {
 debug(choose(-1))
 debug(choose(0))
 debug(choose(1))
 debug(choose(4))
 debug(choose(6))
}`, "-1\n10\n0\n0\n20\n1\n1\n1\n4\n4\n4\n6\n6\n12\n")
}
