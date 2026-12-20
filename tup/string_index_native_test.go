package main

import "testing"

func TestStringIndexByteOffsetsNative(t *testing.T) {
	checkEmbedded(t, `read = fn(offset: Int) Int {
 text = "é\0Z"
 octet = text[offset] || { return 777 }
 int(octet)
}
empty = fn(i: Int) Int {
 text = ""
 octet = text[i] || { return -2 }
 int(octet)
}
main = fx() _ {
 debug(read(0))
 debug(read(1))
 debug(read(2))
 debug(read(3))
 debug(read(4))
 debug(empty(0))
}`, "195\n169\n0\n90\n777\n-2\n")
}

func TestStringIndexFallbackNative(t *testing.T) {
	checkEmbedded(t, `get = fn(i: Int) Int {
 digits = "0123456789ABCDEF"
 b = digits[i] || { return -1 }
 int(b)
}
main = fx() _ {
 debug(get(10))
 debug(get(16))
 debug(get(-1))
 debug(get(0))
 debug(get(15))
 debug(get(-9223372036854775808))
 debug(get(9223372036854775807))
}`, "65\n-1\n-1\n48\n70\n-1\n-1\n")
}
