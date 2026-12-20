package main

import (
	"strings"
	"testing"
)

const genericCount = `Digits[a] = contract(
 new = fn(0) a
 eq? = fn(a,a) Bool
 div = fn(a,Int) a
)
digits[a: Digits] = fn(x: a, base: Int) Int {
 zero = a(0)
 _, total = for n, acc = (x, 0); n != zero { (n / base, acc + 1) }
 total
}
main = fx() { debug(digits(Int(-123),Int(10))) }`

func TestGenericCountNative(t *testing.T) {
	checkEmbedded(t, genericCount, "3\n")
}

func TestGenericCountLiteralBase(t *testing.T) {
	src := strings.Replace(genericCount, "debug(digits(Int(-123),Int(10)))", `debug(digits(Int(-123),10))
 debug(digits(base: 2, x: Int(-123)))`, 1)
	checkEmbedded(t, src, "3\n7\n")
}

func TestGenericCountDefaultBase(t *testing.T) {
	src := strings.Replace(genericCount, "base: Int", "base: 10", 1)
	src = strings.Replace(src, "debug(digits(Int(-123),Int(10)))", `debug(digits(Int(-123)))
 debug(digits(base: 2, x: Int(-123)))
 debug(digits(x: Int(0)))`, 1)
	checkEmbedded(t, src, "3\n7\n0\n")
}

func TestGenericCountProviders(t *testing.T) {
	for _, tc := range []struct{ name, provider, want string }{
		{"comparison", `eq? = fn(a: Int,b: Int) Bool { internal.lt?(a.0,b.0) }`, "0\n"},
		{"division", `div = fn(a: Int,b: Int) Int { 0 }`, "1\n"},
		{"counter", `add = fn(a: Int,b: Int) Int { internal.sub(a.0,b.0) }`, "-3\n"},
	} {
		t.Run(tc.name, func(t *testing.T) { checkEmbedded(t, tc.provider+"\n"+genericCount, tc.want) })
	}
	t.Run("zero", func(t *testing.T) { checkEmbedded(t, strings.Replace(genericCount, "-123", "0", 1), "0\n") })
}
