package main

import "testing"

func TestEmbeddedParameterComparisons(t *testing.T) {
	checkEmbedded(t, `check = fn(x: Int, zero: Int) Int {if x==zero{return 1};0}
order = fn(a: Int, b: Int) Int {if b<a&&a>b{return b};a}
either = fn(a: Int, b: Int) Int {if a<b||b==a{1}else{0}}
same = fn(x: Int) Int {if x==x{x}else{0}}
main = fx() {
 debug(check(6,6))
 debug(check(6,5))
 debug(order(7,-3))
 debug(order(-5,2))
 debug(either(2,2))
 debug(either(3,2))
 debug(same(42))
}`, "1\n0\n-3\n-5\n1\n0\n42\n")
}

func TestEmbeddedParameterComparisonReplacement(t *testing.T) {
	checkEmbedded(t, `lt? = fn(a: Int, b: Int) Bool { internal.gt?(a.0, b.0) }
choose = fn(x: Int, y: Int) Int {if x<y||x<0{x}else{y}}
main = fx() {
 debug(choose(-3,-1))
 debug(choose(-1,-2))
}`, "-1\n-1\n")
}

func TestEmbeddedScalarGuard(t *testing.T) {
	checkEmbedded(t, `check = fn(base: Int) Int {
    if base < 2 || base > 16 { return 1 }
    0
}
small = fn(n: Int) Int {if n<2{return-1}
n}
inside = fn(n: Int) Int {if n>1&&n<17{return n}
0}
main = fx() {
 debug(check(1))
 debug(check(2))
 debug(check(16))
 debug(check(17))
 debug(small(1))
 debug(small(2))
 debug(inside(16))
 debug(inside(17))
}`, "1\n0\n0\n1\n-1\n2\n16\n0\n")
}

func TestEmbeddedShortCircuit(t *testing.T) {
	checkEmbedded(t, `outside = fn(base: Int) Int { if base < 2 || base > 16 { 1 } else { 0 } }
inside = fn(base: Int) Int { if base > 1 && base < 17 { 1 } else { 0 } }
main = fx() {
 debug(outside(1))
 debug(outside(2))
 debug(outside(16))
 debug(outside(17))
 debug(inside(1))
 debug(inside(2))
 debug(inside(16))
 debug(inside(17))
}`, "1\n0\n0\n1\n0\n1\n1\n0\n")
}

func TestEmbeddedShortCircuitReplacements(t *testing.T) {
	checkEmbedded(t, `lt? = fn(x: Int, y: Int) Bool { internal.eq?(x.0, y.0) }
gt? = fn(x: Int, y: Int) Bool { internal.lt?(x.0, y.0) }
either = fn(n: Int) Int { if n < 17 || n > 2 { 1 } else { 0 } }
both = fn(n: Int) Int { if n > 17 && n < 2 { 1 } else { 0 } }
main = fx() {
 debug(either(17))
 debug(either(1))
 debug(either(16))
 debug(both(2))
 debug(both(1))
}`, "1\n1\n0\n1\n0\n")
}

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
