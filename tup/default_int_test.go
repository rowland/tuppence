package main

import "testing"

func TestPublicStringDefaultNative(t *testing.T) {
	checkEmbedded(t, `read = fn(text: String, i: Int) Int {
 b = text[i] || { return -1 }
 int(b)
}
relay = fn(x: Int) String { string(x) }
main = fx() _ {
 debug(read(string(Int(-123)), 0))
 debug(read(string(Int(-123)), 1))
 debug(read(string(Int(-123)), 2))
 debug(read(string(Int(-123)), 3))
 debug(read(string(Int(-123)), 4))
 debug(read(relay(Int(0)), 0))
 debug(read(string(Int(42), 16), 1))
 debug(read(string(Int(42)), 1))
}`, "45\n49\n50\n51\n-1\n48\n65\n50\n")
}

func TestMultipleIntDefaultsNative(t *testing.T) {
	checkEmbedded(t, `pair = fn(a: 0x10, b: 3) Int { a - b }
main = fx() _ {
 debug(pair())
 debug(pair(b: 7))
 debug(pair(0: 0))
 debug(pair(b: 2, a: 9))
}`, "13\n9\n-3\n7\n")
}
