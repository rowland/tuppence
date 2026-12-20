package main

import "testing"

func TestEmbeddedChainedUFCSOperator(t *testing.T) {
	checkEmbedded(t, `shift = fn(n: Int) Int { n.mod(n + 1).int() }
main = fx() { debug(shift(9)) }`, "9\n")
}

func TestEmbeddedChainedUFCS(t *testing.T) {
	checkEmbedded(t, `abs = fn(a: Int) Int { a }
digit = fn(n: Int, base: Int) Int { n.mod(base).abs().int() }
twice = fn(n: Int) Int { n.int().int() }
tap = fx(x: Int) Int {
 debug(x)
 x
}
choose = fn(a: Int, b: Int, c: Int) Int { sub(a, sub(b,c)) }
main = fx() {
 debug(digit(-123,10))
 debug(abs(-4))
 debug(twice(-7))
 debug(Int.new(-3).int())
 debug(tap(10).choose(c: tap(2), b: tap(5)).int())
}`, "3\n-4\n-7\n-3\n10\n2\n5\n7\n")
}

func TestEmbeddedTypedUFCS(t *testing.T) {
	for _, expr := range []string{"n.mod(mod)", "n.mod(1: mod)"} {
		t.Run(expr, func(t *testing.T) {
			checkEmbedded(t, `digit = fn(n: Int, mod: Int) Int { `+expr+` }
main = fx() { debug(digit(-123,10)) }`, "-3\n")
		})
	}
	t.Run("local literal", func(t *testing.T) {
		checkEmbedded(t, `digit = fn(n: Int) Int {
 mod = 10
 n.mod(mod)
}
main = fx() { debug(digit(-123)) }`, "-3\n")
	})
	t.Run("local argument", func(t *testing.T) {
		checkEmbedded(t, `digit = fn(n: Int, base: Int) Int {
 mod = add(base,0)
 n.mod(mod)
}
main = fx() { debug(digit(-123,10)) }`, "-3\n")
	})
	t.Run("home before lexical", func(t *testing.T) {
		checkEmbedded(t, `mod = fn(a: Int, b: Int) Int { b }
digit = fn(n: Int, base: Int) Int { n.mod(base) }
main = fx() {
 debug(digit(-123,10))
 debug(mod(-123,10))
}`, "-3\n10\n")
	})
	t.Run("inapplicable home", func(t *testing.T) {
		checkEmbedded(t, `mod = fn(a: Int) Int { a }
digit = fn(n: Int) Int { n.mod() }
main = fx() { debug(digit(-123)) }`, "-123\n")
	})
	t.Run("argument order", func(t *testing.T) {
		checkEmbedded(t, `tap = fx(x: Int) Int {
 debug(x)
 x
}
choose = fn(a: Int, b: Int, c: Int) Int { sub(a, sub(b,c)) }
digit = fx(n: Int) Int { n.choose(c: tap(2), b: tap(5)) }
main = fx() { debug(digit(10)) }`, "2\n5\n7\n")
	})
	for _, expr := range []string{"mod(n, base)", "n.mod(base)", "n.mod(b: base)", "n.mod(1: base)", "n.int()", "Int.new(-3)", "Int(-3)"} {
		t.Run(expr, func(t *testing.T) {
			want := "-3\n"
			if expr == "n.int()" {
				want = "-123\n"
			}
			checkEmbedded(t, `digit = fn(n: Int, base: Int) Int { `+expr+` }
main = fx() { debug(digit(-123,10)) }`, want)
		})
	}
}
