package main

import (
	"strings"
	"testing"
)

func TestGenericStringLoopStagesNative(t *testing.T) {
	checkEmbedded(t, `Digits[a] = contract(
 new = fn(0) a
 eq? = fn(a,a) Bool
 div = fn(a,Int) a
)
probe[a: Digits] = fn(x: a, base: Int) String {
 if base < 2 || base > 16 { return "invalid base" }
 zero = a(0)
 if x == zero { return "0" }
 text = "ABCD"
 cap = base + 0
 reversed, _, count = for out, j, size = (array(Byte, cap), x, 0); j != zero {
  pos = size + 0
  b = text[pos] || { return "!" }
  (out << b, j / base, size + 1)
 }
 source = String(reversed)
 ordered, _ = for acc, remaining = (array(Byte, cap), count); remaining > 0 {
  i = remaining - 1
  next = source[i] || { return "?" }
  (acc << next, i)
 }
 String(ordered)
}
relay = fn(x: Int, base: Int) String { probe(x,base) }
`+stringLoopReader+`main = fx() _ {
 debug(read(relay(Int(0), 1), 0))
 debug(read(relay(Int(0), 2), 0))
 debug(read(relay(Int(4), 2), 0))
 debug(read(relay(Int(4), 2), 1))
 debug(read(relay(Int(4), 2), 2))
 debug(read(relay(Int(16), 2), 0))
}`, "105\n48\n67\n66\n65\n33\n")
}

func TestGenericStringLoopRelayNative(t *testing.T) {
	checkEmbedded(t, genericRelay+stringLoopReader+`main = fx() _ {
 debug(read(relay(Int(1), 2), 0))
 debug(read(relay(Int(3), 3), 1))
 debug(read(relay(Int(1), 4), 0))
}`, "65\n66\n33\n")
}

func TestGenericStringLoopPrefixNative(t *testing.T) {
	src := strings.NewReplacer("zero = a(0)", `if base < 2 || base > 16 { return "invalid base" }
 zero = a(0)
 if x == zero { return "0" }
 capacity = base + 0`, "array(Byte, 1)", "array(Byte, capacity)").Replace(genericRelay)
	checkEmbedded(t, src+stringLoopReader+`main = fx() _ {
 debug(read(relay(Int(0), 1), 0))
 debug(read(relay(Int(1), 17), 0))
 debug(read(relay(Int(0), 16), 0))
 debug(read(relay(Int(1), 2), 0))
 debug(read(relay(Int(3), 3), 1))
 debug(read(relay(Int(1), 4), 0))
}`, "105\n105\n48\n65\n66\n33\n")
}

const genericRelay = `Digits[a] = contract(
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
`
