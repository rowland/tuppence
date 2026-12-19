package main

import "testing"

func TestEmbeddedTerminalConditional(t *testing.T) {
	checkEmbedded(t, `choose = fn(n: Int) Int { if n < 0 { 1 } else { 2 } }
main = fx() {
 debug(choose(-7))
 debug(choose(0))
 debug(choose(choose(-1)))
}`, "1\n2\n2\n")
}

func TestEmbeddedConditionalProjection(t *testing.T) {
	checkEmbedded(t, `lt? = fn(x: Int, y: Int) Bool { internal.lt?(y.0, x.0) }
choose = fn(n: Int) Int { if n < -1 { n } else { -42 } }
main = fx() {
 debug(choose(7))
 debug(choose(-7))
}`, "7\n-42\n")
}
