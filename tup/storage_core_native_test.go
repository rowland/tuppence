package main

import "testing"

// The embedded core also offers conversions from narrower integer wrappers.
func TestCoreStorageConstruction(t *testing.T) {
	checkEmbedded(t, `direct = fn() Int { Int(0) }
owned = fn() Int { Int.new(100_000) }
main = fx() {
 debug(direct())
 debug(owned())
}`, "0\n100000\n")
}
