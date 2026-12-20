package main

import "testing"

func TestGenericIntegerChoiceNative(t *testing.T) {
	checkEmbedded(t, `digit = fn(n: Int) Int { abs(n) }
main = fx() { debug(digit(-123)) }`, "123\n")
}

func TestGenericIntegerChoiceNonNegative(t *testing.T) {
	checkEmbedded(t, `digit = fn(n: Int) Int { abs(n) }
main = fx() {
 debug(digit(0))
 debug(digit(37))
}`, "0\n37\n")
}

func TestGenericIntegerChoiceAlternative(t *testing.T) {
	checkEmbedded(t, `Branch[t] = contract(
 lt? = fn(t,t) Bool
 sub = fn(t,t) t
)
reflect_low[t: Branch] = fn(y: t) t { if y < 5 { 9 - y } else { y } }
digit = fn(n: Int) Int { reflect_low(n) }
main = fx() {
 debug(digit(3))
 debug(digit(5))
}`, "6\n5\n")
}
