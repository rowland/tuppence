package main

import "testing"

func TestChoiceTemplateNative(t *testing.T) {
	checkEmbedded(t, `choose = fn(x: Int) Int {
 zero = 0
 neg = x < zero
 if neg { x } else { zero }
}
adjust = fn(x: Int) Int {
 zero = 2 - 2
 neg = zero > x
 x + if neg { 1 } else { 0 }
}
main = fx() {
 debug(choose(-7))
 debug(choose(7))
 debug(adjust(-7))
 debug(adjust(7))
}`, "-7\n0\n-6\n7\n")
}

func TestChoiceNative(t *testing.T) {
	checkEmbedded(t, `choose = fn(x: Int, width: Int) Int {
 zero = x - x
 neg = x < zero
 size = width + if neg { 1 } else { 0 }
 size + if neg { 1 } else { 0 }
}
main = fx() {
 debug(choose(-9223372036854775808, 20))
 debug(choose(0, 20))
 debug(choose(9223372036854775807, 20))
}`, "22\n20\n20\n")
}

func TestChoiceReferences(t *testing.T) {
	checkEmbedded(t, `choose = fn(x: Int, width: Int) Int {
 zero = x - x
 positive = x > zero
 if positive { x } else { zero }
}
main = fx() {
 debug(choose(-7, 10))
 debug(choose(7, 10))
}`, "0\n7\n")
}

func TestChoiceLeftOperand(t *testing.T) {
	checkEmbedded(t, `choose = fn(x: Int, width: Int) Int {
 same = x == width
 if same { 20 } else { 10 } - width
}
main = fx() {
 debug(choose(3, 3))
 debug(choose(2, 3))
}`, "17\n7\n")
}
