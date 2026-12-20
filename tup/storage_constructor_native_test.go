package main

import "testing"

func TestStorageConstructorLocals(t *testing.T) {
	newBodyApp(t, "zero = Int(0)\nother = Int.new(7)\ndebug(zero)\ndebug(other)").build(t, "0\n7\n")
}

func TestStorageConstructorNative(t *testing.T) {
	a := executableFixture(t, `low = fn() Int { Int(-9223372036854775808) }
high = fn() Int { Int.new(9223372036854775807) }
main = fx() {
 debug(low())
 debug(high())
}`, "")
	a.build(t, "-9223372036854775808\n9223372036854775807\n")
}
