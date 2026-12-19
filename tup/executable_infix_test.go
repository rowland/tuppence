package main

import "testing"

func TestRuntimeInfixProduct(t *testing.T) {
	checkEmbedded(t, `product = fn(a: Int, b: Int) Int { a * b }
main = fx() _ { debug(product(6, 7)) }`, "42\n")
}

func TestRuntimeInfixMixed(t *testing.T) {
	checkEmbedded(t, `mix = fn(a: Int, b: Int) Int { (100 - a * b) / 2 + b % 4 }
main = fx() _ { debug(mix(6, 7)) }`, "32\n")
}

func TestRuntimeInfixLexicalOrder(t *testing.T) {
	checkEmbedded(t, `mul = fn(a: Int, b: Int) Int { a - b }
tap = fx(n: Int) Int {
 debug(n)
 n
}
main = fx() _ {
 debug(add(b: tap(9) * tap(4), a: tap(3) % 2))
}`, "9\n4\n3\n6\n")
}

func TestRuntimeInfixStatement(t *testing.T) {
	checkEmbedded(t, `mul = fx(a: Int, b: Int) Int {
 debug(b)
 a
}
f = fx(x: Int, y: Int) Int {
 x * y
 x
}
main = fx() _ { debug(f(6, 7)) }`, "7\n6\n")
}

func TestRuntimeInfixLocals(t *testing.T) {
	checkEmbedded(t, `scale = fn(x: Int) Int {
 n = 3
 y = x * n
 y - 1
}
main = fx() _ {
 v = scale(5) + 7
 debug(v * 2)
 debug(v / 0)
}`, "42\n0\n")
}
