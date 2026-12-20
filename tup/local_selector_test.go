package main

import "testing"

func TestComputedLocalSelector(t *testing.T) {
	for _, expr := range []string{"n.mod(mod)", "(n).mod(mod)", "n.int().mod(mod)", "(n.int()).mod(mod)"} {
		t.Run(expr, func(t *testing.T) {
			checkEmbedded(t, `digit = fn(n: Int,base: Int) Int {
 mod = add(base,0)
 `+expr+`
}
main = fx() { debug(digit(-123,10)) }`, "-3\n")
		})
	}
}
