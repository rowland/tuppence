package main

import "testing"

func TestGenericStringLoopRelayNative(t *testing.T) {
	checkEmbedded(t, `Digits[a] = contract(
 new = fn(0) a
 eq? = fn(a,a) Bool
 div = fn(a,Int) a
)
probe[a: Digits] = fn(x: a, base: Int) String { zero = a(0)
 text = "AB"
 _, result = for j, out = (x, array(Byte, 1)); j != zero {
  pos = base - 2
  b = text[pos] || { return "!" }
  (j / base, out << b)
 }
 String(result) }
relay = fn(x: Int, base: Int) String { probe(x,base) }
`+stringLoopReader+`main = fx() _ {
 debug(read(relay(Int(1), 2), 0))
 debug(read(relay(Int(3), 3), 1))
 debug(read(relay(Int(1), 4), 0))
}`, "65\n66\n33\n")
}
