package main

import "testing"

func TestIntInequalityDigits(t *testing.T) {
	checkEmbedded(t, `digits = fn(x: Int, base: Int) Int {
 _, count = for n, size = (x, 0); n != 0 { (n / base, size + 1) }
 count
}
main = fx() {
 debug(digits(-9223372036854775808, 10))
 debug(digits(255, 16))
 debug(digits(0, 2))
 debug(digits(-101, 10))
 debug(digits(1024, 2))
}`, "19\n2\n0\n3\n11\n")
}

func TestIntInequality(t *testing.T) {
	for name, body := range map[string]string{
		"guard":  `if x != y {return 1};0`,
		"choice": `if x != y {1}else{0}`,
		"saved":  `different = x != y; if different {1}else{0}`,
		"left":   `if x != y && y == y {1}else{0}`,
		"right":  `if x < x || x != y {1}else{0}`,
	} {
		t.Run(name, func(t *testing.T) {
			checkEmbedded(t, `check = fn(x: Int, y: Int) Int {`+body+`}
main = fx() {
 debug(check(3,3))
 debug(check(-3,3))
}`, "0\n1\n")
		})
	}
}

func TestIntInequalityProvider(t *testing.T) {
	checkEmbedded(t, `eq? = fn(a: Int, b: Int) Bool { internal.gt?(a.0, b.0) }
check = fn(x: Int, y: Int) Int { if x != y {1}else{0} }
same = fn(x: Int, y: Int) Int { if x == y {1}else{0} }
main = fx() {
 debug(check(3,2))
 debug(check(3,3))
 debug(same(3,2))
 debug(same(3,3))
}`, "0\n1\n1\n0\n")
}
