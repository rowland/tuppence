package main

import "testing"

func TestGuardAliasNative(t *testing.T) {
	checkEmbedded(t, `trace = fx(n: Int) Int {
 debug(n)
 n
}
check = fx(n: Int) Int {
 a = trace(n)
 b = a
 if b < 0 { return a }
 c = b
 d = trace(c)
 e = d
 if e == 0 { return e }
 c
}
main = fx() _ {
 debug(check(-1))
 debug(check(0))
 debug(check(3))
}
`, "-1\n-1\n0\n0\n0\n3\n3\n3\n")
}
