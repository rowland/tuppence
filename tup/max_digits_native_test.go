package main

import "testing"

func TestMaxDigitsConstructorReceiver(t *testing.T) {
	checkEmbedded(t, `main = fx() {
 debug(Int(42).max_digits())
 debug(Int.new(42).max_digits())
 debug(Int(-123).max_digits(base: 2))
 debug(Int(42).max_digits(1: 16))
 debug(Int(42).add(1).max_digits())
}`, "20\n20\n64\n17\n20\n")
}

func TestMaxDigitsLocalReceiver(t *testing.T) {
	checkEmbedded(t, `capacity = fn(n: Int) Int {
 x = n + 1
 x.max_digits()
}
main = fx() {
 x = Int(42)
 y = x.add(1)
 debug(x.max_digits())
 debug(max_digits(x))
 debug(x.max_digits(base: 2))
 debug(y.max_digits(1: 16))
 debug(y.sub(x))
 debug(capacity(7))
}`, "20\n20\n64\n17\n1\n20\n")
}

func TestMaxDigitsLiteralBase(t *testing.T) {
	checkEmbedded(t, `main = fx() {
 debug(max_digits(Int(-123), 10))
 debug(max_digits(base: 16, x: Int(42)))
}`, "20\n17\n")
}

// Use the embedded generic definition, including its conservative base-16
// bound and fallback. These are capacities, not lengths of formatted strings.
func TestMaxDigitsNative(t *testing.T) {
	checkEmbedded(t, `width = fn(x: Int, base: Int) Int {
 zero = x - x
 neg = x < zero
 max_digits(x, base) + if neg { 1 } else { 0 }
}
main = fx() {
 debug(width(-9223372036854775808, 2))
 debug(width(9223372036854775807, 8))
 debug(width(-1, 10))
 debug(width(0, 10))
 debug(width(1, 16))
 debug(width(-1, 3))
}`, "65\n22\n21\n20\n17\n65\n")
}
