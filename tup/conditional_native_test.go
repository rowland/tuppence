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

func TestEmbeddedTerminalPredicates(t *testing.T) {
	checkEmbedded(t, `upper = fn(base: Int) Int { if base > 16 { 1 } else { 0 } }
equal = fn(n: Int) Int { if n == -1 { 2 } else { 3 } }
main = fx() {
 debug(upper(17))
 debug(upper(16))
 debug(upper(-1))
 debug(equal(-1))
 debug(equal(0))
}`, "1\n0\n0\n2\n3\n")
}

func TestEmbeddedTerminalPredicateReplacements(t *testing.T) {
	checkEmbedded(t, `gt? = fn(x: Int, y: Int) Bool { internal.gt?(y.0, x.0) }
eq? = fn(x: Int, y: Int) Bool { internal.gt?(x.0, y.0) }
lt? = fn(x: Int, y: Int) Bool { internal.eq?(x.0, y.0) }
upper = fn(n: Int) Int { if n > 0 { 1 } else { 0 } }
equal = fn(n: Int) Int { if n == 0 { 2 } else { 3 } }
lower = fn(n: Int) Int { if n < 0 { 4 } else { 5 } }
main = fx() {
 debug(upper(-1))
 debug(upper(1))
 debug(equal(1))
 debug(equal(0))
 debug(lower(0))
 debug(lower(-1))
}`, "1\n0\n2\n3\n4\n5\n")
}

func TestEmbeddedConditionalProjection(t *testing.T) {
	checkEmbedded(t, `lt? = fn(x: Int, y: Int) Bool { internal.lt?(y.0, x.0) }
choose = fn(n: Int) Int { if n < -1 { n } else { -42 } }
main = fx() {
 debug(choose(7))
 debug(choose(-7))
}`, "7\n-42\n")
}
