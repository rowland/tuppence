package main

import "testing"

func TestComputedGuardNative(t *testing.T) {
	checkEmbedded(t, `check = fn(x: Int) Int {
 zero = x - x
 if x == zero { return 1 }
 0
}
main = fx() {
 debug(check(0))
 debug(check(-1))
 debug(check(1))
 debug(check(-9223372036854775808))
 debug(check(9223372036854775807))
}`, "1\n0\n0\n0\n0\n")
}

func TestComputedGuardLexical(t *testing.T) {
	checkEmbedded(t, `sub = fn(a: Int, b: Int) Int { a }
check = fn(x: Int) Int {
 same = x - x
 if x == same { return same }
 0
}
main = fx() { debug(check(42)) }`, "42\n")
}

func TestComputedGuardReuse(t *testing.T) {
	checkEmbedded(t, `trace = fx(n: Int) Int { debug(n)
 n }
check = fx(x: Int) Int {
 a = trace(x)
 b = a + 1
 if b < 0 || x == a { return b }
 a
}
main = fx() {
 debug(check(-3))
 debug(check(6))
}`, "-3\n-2\n6\n7\n")
}
