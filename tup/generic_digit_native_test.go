package main

import (
	"os"
	"strings"
	"testing"
)

func TestGenericDigitNative(t *testing.T) {
	data, err := os.ReadFile("../lib/core-numeric.tup")
	if err != nil {
		t.Fatal(err)
	}
	contracts, _, ok := strings.Cut(string(data), "sqr[")
	if !ok {
		t.Fatal("missing numeric contract boundary")
	}
	checkEmbedded(t, contracts+`digit_sum[a: IntegerFormat] = fn(x: a, base: Int) Int {
 zero = a(0)
 _, total = for n, acc = (x, 0); n != zero {
  digit = n.mod(base).abs().int()
  (n / base, acc + digit)
 }
 total
}
main = fx() { debug(digit_sum(Int(-123),Int(10))) }
`, "6\n")
}
