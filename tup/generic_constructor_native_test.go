package main

import "testing"

func TestGenericConstructionBound(t *testing.T) {
	checkEmbedded(t, `Values[a] = contract(
 new[a, 0] = fn(0) a
 new[a, 100_000] = fn(0x186A0) a
)
Build[a] = Values[a] | contract(
 add = fn(a, a) a
)
produce[t: Build] = fn(x: t) t {
 first = t.new(0)
 second = t(100_000)
 first + second
}
use = fn(x: Int) Int { produce(x) }
main = fx() { debug(use(77)) }`, "100000\n")
}

func TestGenericConstructionComposition(t *testing.T) {
	checkEmbedded(t, `produce[a] = fn(x: a) a { first = a(0)
 second = a(100_000)
 first + second }
use = fn(x: Int) Int { produce(x) }
main = fx() { debug(use(77)) }`, "100000\n")
}

func TestGenericConstructionOperands(t *testing.T) {
	for _, tc := range []struct{ body, want string }{
		{"m = 42; t(m)", "42\n"},
		{"m = -42; alias = m; t.new(alias)", "-42\n"},
		{"t(1) + t(2)", "3\n"},
		{"(t(1) + t(2)) * (t(3) + t(4))", "21\n"},
		{"t.new(1) + t.new(2)", "3\n"},
		{"x + t(1)", "8\n"},
		{"t(1) + x", "8\n"},
	} {
		t.Run(tc.body, func(t *testing.T) {
			checkEmbedded(t, `build[t] = fn(x: t) t { `+tc.body+` }
use = fn(x: Int) Int { build(x) }
main = fx() { debug(use(7)) }`, tc.want)
		})
	}
}

func TestGenericConstructionNative(t *testing.T) {
	checkEmbedded(t, `make_zero[a] = fn(x: a) a { a(0) }
use = fn(x: Int) Int { make_zero(x) }
main = fx() {
 debug(use(-9223372036854775808))
 debug(use(7))
}`, "0\n0\n")
}
